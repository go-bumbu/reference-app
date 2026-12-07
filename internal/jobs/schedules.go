package jobs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-bumbu/tempo/schedule"
	"github.com/google/uuid"
	"github.com/reugn/go-quartz/quartz"
)

// MaxCronLen caps the length of a cron expression.
const MaxCronLen = 100

// MaxCronYear is the last year the year field of a cron may name. The
// scheduler keeps fire times as int64 Unix nanoseconds, which end on
// 2262-04-11: a later fire time wraps around to a wrong one (2263 to 1678,
// 3940 to 2186), though the quartz parser takes years up to 3940. 2261 is the
// last year every fire time of which fits, so every year the field takes fires
// correctly; 2262 would fire wrong after April 11. Past 2262-04-11 no cron
// fires correctly, with a year field or without one.
const MaxCronYear = 2261

// neverFires is the ValidationError message of an enabled schedule whose cron
// never fires again: every date it names has passed, as with a year field of
// past years only. Create and Update refuse it before they reach the
// scheduler (see expired), so the call changes nothing. A disabled schedule
// registers no trigger, so it is stored.
const neverFires = "never fires again, since every date it names has passed"

// cronNeverFires is the message when the cron at fault is the input.
const cronNeverFires = neverFires + ": change it, or disable the schedule to keep it"

// Schedule runs a job for its tenant whenever Cron fires.
type Schedule struct {
	ID  string
	Job string
	// Cron is the stored Quartz form (seconds first): 6 fields, or 7 with a
	// year field (`*`, `?`, or a number, list, range or step of years from
	// 1970 to MaxCronYear, 2261). A year that has passed never fires. Create and Update
	// refuse a cron whose dates have all passed on an enabled schedule, but an
	// enabled schedule's last date can pass after it was saved: see NextRunAt.
	Cron    string
	Enabled bool
	// NextRunAt is when it fires next. It is zero while the schedule is
	// disabled, and on an enabled schedule whose cron never fires again: one
	// whose last date passed after it was saved. The scheduler drops it after
	// its last fire, and Start skips it with a "skipping schedule" warning,
	// so it does not stop the server. It stays Enabled, and an update that
	// leaves it enabled without a new cron, even one that changes nothing, is
	// a ValidationError on enabled; one with a new cron that has also passed
	// is a ValidationError on cron. Disabling it, or a cron that fires again,
	// clears it.
	NextRunAt time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ScheduleInput holds the fields of a new schedule.
type ScheduleInput struct {
	Cron    string
	Enabled bool
}

// SchedulePatch changes a schedule; a nil field is left as it is.
type SchedulePatch struct {
	Cron    *string
	Enabled *bool
}

// Jobs returns every job of the catalogue with the actor's tenant's schedules
// of it.
func (s *Service) Jobs(ctx context.Context, a Actor) ([]Job, error) {
	if a.TenantID == "" {
		return nil, ErrNoTenant
	}
	owned, err := s.tenantSchedules(ctx, a.TenantID)
	if err != nil {
		return nil, err
	}
	out := make([]Job, 0, len(s.defs))
	for _, d := range s.defs {
		j := Job{Name: d.name, Title: d.title, Description: d.description, Schedules: []Schedule{}}
		for _, sc := range owned {
			if sc.Job == d.name {
				j.Schedules = append(j.Schedules, sc)
			}
		}
		out = append(out, j)
	}
	return out, nil
}

// CreateSchedule adds a schedule that runs the job for the actor's tenant.
func (s *Service) CreateSchedule(ctx context.Context, a Actor, job string, in ScheduleInput) (Schedule, error) {
	if err := s.checkJob(a, job); err != nil {
		return Schedule{}, err
	}
	cron, err := validateCron(in.Cron)
	if err != nil {
		return Schedule{}, err
	}
	params, err := paramsFor(a.TenantID)
	if err != nil {
		return Schedule{}, err
	}

	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	owned, err := s.tenantSchedules(ctx, a.TenantID)
	if err != nil {
		return Schedule{}, err
	}
	n := 0
	for _, sc := range owned {
		if sc.Job == job {
			n++
		}
	}
	if n >= MaxSchedulesPerJob {
		return Schedule{}, ErrTooManySchedules
	}
	if in.Enabled && s.expired(cron) {
		return Schedule{}, &ValidationError{Field: "cron", Msg: cronNeverFires}
	}
	info, err := s.sched.Create(ctx, schedule.Schedule{TaskName: job, Cron: cron, Params: params, Enabled: in.Enabled})
	if errors.Is(err, quartz.ErrTriggerExpired) {
		// its last date passed since expired: the scheduler undid the save
		return Schedule{}, &ValidationError{Field: "cron", Msg: cronNeverFires}
	}
	if err != nil {
		return Schedule{}, fmt.Errorf("create schedule: %w", err)
	}
	return toSchedule(info), nil
}

// UpdateSchedule changes the cron expression or the enabled flag of one of
// the actor's tenant's schedules of the job.
func (s *Service) UpdateSchedule(ctx context.Context, a Actor, job, id string, p SchedulePatch) (Schedule, error) {
	if err := s.checkJob(a, job); err != nil {
		return Schedule{}, err
	}
	var cron string
	if p.Cron != nil {
		c, err := validateCron(*p.Cron)
		if err != nil {
			return Schedule{}, err
		}
		cron = c
	}

	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	info, err := s.ownedSchedule(ctx, a, job, id)
	if err != nil {
		return Schedule{}, err
	}
	// tempo's Update replaces the whole schedule: start from the stored one
	upd := info.Schedule
	if p.Cron != nil {
		upd.Cron = cron
	}
	if p.Enabled != nil {
		upd.Enabled = *p.Enabled
	}
	// Checked before the scheduler: on a failed update it restores the stored
	// schedule, and logs an error when that one has expired too.
	if upd.Enabled && s.expired(upd.Cron) {
		return Schedule{}, neverFiresError(p)
	}
	out, err := s.sched.Update(ctx, upd)
	if errors.Is(err, schedule.ErrScheduleNotFound) {
		return Schedule{}, ErrScheduleNotFound
	}
	if errors.Is(err, quartz.ErrTriggerExpired) {
		// its last date passed since expired: the scheduler undid the save
		return Schedule{}, neverFiresError(p)
	}
	if err != nil {
		return Schedule{}, fmt.Errorf("update schedule: %w", err)
	}
	return toSchedule(out), nil
}

// neverFiresError is the ValidationError of a patch that leaves a schedule
// enabled with a cron that never fires again. The field at fault is the one
// the patch sets: a new cron, or else enabled, on a stored cron that never
// fires again.
func neverFiresError(p SchedulePatch) error {
	if p.Cron != nil {
		return &ValidationError{Field: "cron", Msg: cronNeverFires}
	}
	return &ValidationError{Field: "enabled", Msg: "must be false: the schedule's cron " + neverFires}
}

// expired reports whether cron, a valid Quartz form, never fires again in the
// scheduler's time zone: every date it names has passed. The scheduler would
// refuse to register it (quartz.ErrTriggerExpired). Any other error is left to
// the scheduler, which builds the same trigger and reports it.
func (s *Service) expired(cron string) bool {
	trigger, err := quartz.NewCronTriggerWithLoc(schedule.NormalizeCron(cron), s.loc)
	if err != nil {
		return false
	}
	_, err = trigger.NextFireTime(time.Now().UnixNano())
	return errors.Is(err, quartz.ErrTriggerExpired)
}

// DeleteSchedule deletes one of the actor's tenant's schedules of the job.
// Runs it queued already are not affected.
func (s *Service) DeleteSchedule(ctx context.Context, a Actor, job, id string) error {
	if err := s.checkJob(a, job); err != nil {
		return err
	}
	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	info, err := s.ownedSchedule(ctx, a, job, id)
	if err != nil {
		return err
	}
	err = s.sched.Delete(ctx, info.ID)
	if errors.Is(err, schedule.ErrScheduleNotFound) {
		return ErrScheduleNotFound
	}
	if err != nil {
		return fmt.Errorf("delete schedule: %w", err)
	}
	return nil
}

func (s *Service) checkJob(a Actor, job string) error {
	if a.TenantID == "" {
		return ErrNoTenant
	}
	if !s.hasDefinition(job) {
		return ErrJobNotFound
	}
	return nil
}

// tenantSchedules returns the tenant's schedules of every job, oldest first.
// The scheduler has no lookup by tenant (nor by job): it lists them all, and
// the tenant comes from each schedule's params.
func (s *Service) tenantSchedules(ctx context.Context, tenantID string) ([]Schedule, error) {
	all, err := s.sched.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list schedules: %w", err)
	}
	var out []Schedule
	for _, info := range all {
		if tenantOf(info.Params) == tenantID {
			out = append(out, toSchedule(info))
		}
	}
	slices.SortFunc(out, func(x, y Schedule) int {
		if c := x.CreatedAt.Compare(y.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	return out, nil
}

// ownedSchedule returns the schedule id names when it is the actor's tenant's
// schedule of job; anything else is ErrScheduleNotFound.
func (s *Service) ownedSchedule(ctx context.Context, a Actor, job, id string) (schedule.ScheduleInfo, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return schedule.ScheduleInfo{}, ErrScheduleNotFound
	}
	info, err := s.sched.Get(ctx, uid)
	if errors.Is(err, schedule.ErrScheduleNotFound) {
		return schedule.ScheduleInfo{}, ErrScheduleNotFound
	}
	if err != nil {
		return schedule.ScheduleInfo{}, fmt.Errorf("read schedule: %w", err)
	}
	if info.TaskName != job || tenantOf(info.Params) != a.TenantID {
		return schedule.ScheduleInfo{}, ErrScheduleNotFound
	}
	return info, nil
}

// validateCron checks a cron expression and returns its stored Quartz form: 6
// fields, or 7 when it has the optional year field. The year field takes years
// from 1970 to MaxCronYear: the quartz parser rejects one before 1970, such as
// 1969, and yearsFit one after MaxCronYear; past years in that range are kept
// (a year that has passed never fires). Besides being valid, it must fire at
// most once a minute: the seconds field is one number. A tenant cannot keep
// the shared workers busy every second.
//
// It must also name a date that exists (see datesExist): go-quartz does not
// skip a day the month lacks, but fires on a day of the next month instead,
// 30 February on 2 March. That still happens to a cron that also names real
// dates, when its next fire is computed from a time that is not one of them,
// as when the schedule is saved or the server starts: then `0 0 0 29 2 ?` can
// fire on 1 March of a year that is not a leap year, and `0 0 0 31 4,5 ?` on
// 1 May. Refusing those would refuse crons that also fire correctly.
//
// A number out of its field's range is refused in a list too (see
// fieldsInRange): the quartz parser takes month 0 in `0,1` and fires it in
// December.
func validateCron(expr string) (string, error) {
	expr = strings.TrimSpace(expr)
	switch {
	case expr == "":
		return "", &ValidationError{Field: "cron", Msg: "must not be empty"}
	case utf8.RuneCountInString(expr) > MaxCronLen:
		return "", &ValidationError{Field: "cron", Msg: fmt.Sprintf("must be at most %d characters", MaxCronLen)}
	}
	// One space between fields, so the stored form has no runs of whitespace.
	// NormalizeCron rejoins only a 5-field expression, and the quartz parser
	// collapses only runs of space, \t, \n, \f and \r: before this, it stored a
	// 6-field one with its double spaces and rejected one separated by \v, NBSP
	// or another Unicode space.
	expr = strings.Join(strings.Fields(expr), " ")
	if err := schedule.ValidateCron(expr); err != nil {
		return "", &ValidationError{Field: "cron", Msg: err.Error()}
	}
	cron := schedule.NormalizeCron(expr)
	seconds := strings.Fields(cron)[0]
	if strings.Trim(seconds, "0123456789") != "" {
		return "", &ValidationError{Field: "cron", Msg: "may fire at most once a minute: the seconds field must be one number"}
	}
	fields := strings.Fields(cron)
	if len(fields) == 7 && !yearsFit(fields[6]) {
		return "", &ValidationError{Field: "cron", Msg: fmt.Sprintf("the year field must name years up to %d only", MaxCronYear)}
	}
	if msg := fieldsInRange(fields); msg != "" {
		return "", &ValidationError{Field: "cron", Msg: msg}
	}
	if msg := datesExist(fields); msg != "" {
		return "", &ValidationError{Field: "cron", Msg: msg}
	}
	return cron, nil
}

// yearsFit reports whether every year a valid Quartz year field names is at
// most MaxCronYear: each number of it, alone, in a list, or as either end of a
// range. A step with no end (`2027/2`, `*/5`) names no last year: like `*`, it
// fires as a cron with no year field does, so only its start counts. The
// quartz parser has checked the syntax and the lower bound.
func yearsFit(field string) bool {
	for part := range strings.SplitSeq(field, ",") {
		years, _, _ := strings.Cut(part, "/")
		from, to, _ := strings.Cut(years, "-")
		for _, y := range []string{from, to} {
			if n, err := strconv.Atoi(y); err == nil && n > MaxCronYear {
				return false
			}
		}
	}
	return true
}

// toSchedule maps a tempo schedule onto a Schedule. Its times are truncated to
// microseconds, the finest every database keeps: tempo returns a created
// schedule with nanoseconds, which Postgres would not give back on a later read.
func toSchedule(info schedule.ScheduleInfo) Schedule {
	sc := Schedule{
		ID:        info.ID.String(),
		Job:       info.TaskName,
		Cron:      info.Cron,
		Enabled:   info.Enabled,
		CreatedAt: utc(info.CreatedAt).Truncate(time.Microsecond),
		UpdatedAt: utc(info.UpdatedAt).Truncate(time.Microsecond),
	}
	if info.NextFireAt != nil {
		sc.NextRunAt = info.NextFireAt.UTC()
	}
	return sc
}
