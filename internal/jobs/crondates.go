package jobs

import (
	"fmt"
	"strconv"
	"strings"
)

// monthNames are the names a Quartz month field takes, in any case, for 1 to 12.
var monthNames = []string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}

// weekdayNames are the names a Quartz day-of-week field takes, in any case,
// for 1 (Sunday) to 7.
var weekdayNames = []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}

// cronFields are the fields of a Quartz cron, in order: the range of numbers
// each takes (names[0] is lo), the characters of a form cronValues does not
// read, which the quartz parser checks against the range itself, and what the
// field must name, for the message that refuses it.
var cronFields = []struct {
	lo, hi int
	names  []string
	skip   string
	want   string
}{
	{lo: 0, hi: 59, want: "the seconds field must name seconds from 0 to 59 only"},
	{lo: 0, hi: 59, want: "the minute field must name minutes from 0 to 59 only"},
	{lo: 0, hi: 23, want: "the hour field must name hours from 0 to 23 only"},
	{lo: 1, hi: 31, skip: "LW", want: "the day-of-month field must name days from 1 to 31 only"},
	{lo: 1, hi: 12, names: monthNames, want: "the month field must name months from 1 to 12 only"},
	// SUN to SAT: a 5-field cron numbers them 0 (or 7) to 6, its Quartz form 1 to 7
	{lo: 1, hi: 7, names: weekdayNames, skip: "L#", want: "the day-of-week field must name days from SUN to SAT only"},
	{lo: 1970, hi: MaxCronYear, want: fmt.Sprintf("the year field must name years from 1970 to %d only", MaxCronYear)},
}

// fieldsInRange checks that every field of fields, a valid Quartz cron of 6 or
// 7 fields, names numbers in its range only, and returns why one does not, or
// "". The quartz parser takes a number out of its range in a list, and fires
// it at another time: month 0 in the December before, month 13 in the January
// after, day 0 on the last day of the month before, minute 60 at minute 0 of
// the next hour, hour 25 at 1:00 of the next day, day of the week 8 on Sunday,
// and day of the week 0 once, on a Saturday, after which the trigger expires.
// The seconds field takes one number only (see validateCron), so it has no
// list today. The year field takes years up to MaxCronYear anywhere in it,
// though the quartz parser takes them up to 3940: a later one fires at a wrong
// time. A step with no end (`2027/2`, `*/5`) is taken, so only its start
// counts, and `2262/2` is refused: go-quartz fills it up to 3940, as it does
// `*`, so its fire times after 2261 wrap as those of `*` do (see MaxCronYear).
// `2027/300` fires in 2027, and next in 1742.
func fieldsInRange(fields []string) string {
	for i, c := range cronFields[:len(fields)] {
		if strings.ContainsAny(fields[i], c.skip) {
			continue
		}
		if _, ok := cronValues(fields[i], c.lo, c.hi, c.names); !ok {
			return c.want
		}
	}
	return ""
}

// datesExist checks that fields, a valid Quartz cron of 6 or 7 fields whose
// numbers are in range (fieldsInRange), names a date that exists, and returns
// why it does not, or "". A day of the month that no month it names has, as
// 30 February or 31 April, never comes, and go-quartz would fire on a day of
// the next month instead. 29 February comes in leap years only: a cron that
// names no other date needs a year field that takes a leap year, one up to
// MaxCronYear (fieldsInRange), past ones included (a year that has passed never
// fires). A day relative to the month (L, L-3, 15W, LW) and a day of the week
// (a day-of-month field `?`) come every month.
func datesExist(fields []string) string {
	if strings.ContainsAny(fields[3], "LW") {
		return ""
	}
	days, ok := cronValues(fields[3], 1, 31, nil)
	if !ok {
		return ""
	}
	months, ok := cronValues(fields[4], 1, 12, monthNames)
	if !ok {
		return ""
	}
	leapDay := false
	for _, m := range months {
		for _, d := range days {
			switch {
			case m == 2 && d == 29:
				leapDay = true
			case d <= daysInMonth[m-1]:
				return ""
			}
		}
	}
	if !leapDay {
		return "never fires: no month it names has a day of the month it names, as with 30 February or 31 April"
	}
	if len(fields) == 7 && !takesLeapYear(fields[6]) {
		return fmt.Sprintf("never fires: it names no date but 29 February, and its year field no leap year up to %d",
			MaxCronYear)
	}
	return ""
}

// daysInMonth is the number of days of each month in a year that is not a
// leap year.
var daysInMonth = [12]int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}

// takesLeapYear reports whether a valid Quartz year field takes a leap year
// up to MaxCronYear.
func takesLeapYear(field string) bool {
	years, ok := cronValues(field, 1970, MaxCronYear, nil)
	if !ok {
		return true
	}
	for _, y := range years {
		if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
			return true
		}
	}
	return false
}

// cronValues returns the numbers a field of a valid Quartz cron names, as the
// quartz parser reads it: `*` and `?` name every one from lo to hi; a list
// names those of its parts; a part is a number or a name (names[0] is lo), a
// range `a-b`, or a step `a/n`, `*/n` or `a-b/n`, of which one with no end
// runs to hi. ok is false on a field that names a number below lo or above hi,
// as either end of a range or step, or that it cannot read. The quartz parser
// refuses a field it cannot read, and a number out of its range alone, as an
// end of a range or as the start of a step, but it takes one in a list, as
// month 0 in `0,1` (see fieldsInRange). Its year range runs to 3940, past the
// hi of a year field, MaxCronYear.
func cronValues(field string, lo, hi int, names []string) (values []int, ok bool) {
	for part := range strings.SplitSeq(field, ",") {
		from, to, step, ok := cronPart(part, lo, hi, names)
		if !ok || from < lo || from > hi || to < lo || to > hi {
			return nil, false
		}
		for v := from; v <= to; v += step {
			values = append(values, v)
		}
	}
	return values, true
}

// cronPart reads one part of a list of a Quartz cron field (see cronValues):
// the numbers from from to to, every step of them.
func cronPart(part string, lo, hi int, names []string) (from, to, step int, ok bool) {
	span, stepText, hasStep := strings.Cut(part, "/")
	step = 1
	if hasStep {
		n, err := strconv.Atoi(stepText)
		if err != nil || n < 1 {
			return 0, 0, 0, false
		}
		step = n
	}
	if span == "*" || span == "?" {
		return lo, hi, step, true
	}
	if first, last, isRange := strings.Cut(span, "-"); isRange {
		from, okFrom := cronNumber(first, lo, names)
		to, okTo := cronNumber(last, lo, names)
		return from, to, step, okFrom && okTo
	}
	from, ok = cronNumber(span, lo, names)
	if !hasStep {
		return from, from, step, ok
	}
	return from, hi, step, ok
}

// cronNumber reads a number, or a name of names, the first of which is lo.
func cronNumber(s string, lo int, names []string) (int, bool) {
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	for i, name := range names {
		if strings.EqualFold(s, name) {
			return lo + i, true
		}
	}
	return 0, false
}
