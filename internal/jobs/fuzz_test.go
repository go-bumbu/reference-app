package jobs

import (
	"strings"
	"testing"
)

// FuzzValidateCron feeds validateCron cron expressions it was not written for.
// It must not panic, and the normalized form it returns, the one stored, must
// validate again to itself, so a stored schedule survives a later update.
//
// `make test` runs the seeds below and testdata/fuzz/FuzzValidateCron;
// `make fuzz` explores further.
func FuzzValidateCron(f *testing.F) {
	for _, seed := range []string{
		"0 3 * * *",
		"30 0 9 * * MON-FRI",
		"30 0  9 * * MON-FRI",
		" 0  */15 * * 1-5 ",
		"0 0 12 ? * 0,6",
		"",
		"not a cron",
		"*/10 * * * * *",
		strings.Repeat("1", MaxCronLen+1),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, expr string) {
		cron, err := validateCron(expr)
		if err != nil {
			return
		}
		again, err := validateCron(cron)
		if err != nil {
			t.Fatalf("validateCron(%q) = %q, which fails validation: %v", expr, cron, err)
		}
		if again != cron {
			t.Fatalf("validateCron(%q) = %q, but validating that gives %q", expr, cron, again)
		}
	})
}
