package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-bumbu/tempo/dbschedule"
	"github.com/go-bumbu/tempo/schedule"
	"github.com/go-bumbu/testdbs"
	"github.com/google/uuid"
	"github.com/reugn/go-quartz/quartz"
	"gorm.io/gorm"
)

// TestMain prepares the databases every test runs against: SQLite always, and
// Postgres (in a container, needs docker) with TESTDBS_ALL=1.
func TestMain(m *testing.M) {
	testdbs.InitCustomDbs(
		[]testdbs.TargetDb{&testdbs.SqliteNoCgo{}},
		[]testdbs.TargetDb{testdbs.NewPostgres("")},
	)
	code := m.Run()
	if err := testdbs.Clean(); err != nil {
		fmt.Fprintf(os.Stderr, "clean test dbs: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

// dbSeq numbers the databases forEachDB opens. testdbs hands back the same
// database for the same name, so a name of the test alone would give a test run
// again (go test -count=N) the schedules and runs of its earlier runs.
var dbSeq atomic.Int64

// forEachDB runs fn once per test database, each with a fresh database of its
// own: its name starts with a number no other call gets (a long name is cut at
// its end, so the number goes first).
func forEachDB(t *testing.T, fn func(t *testing.T, db *gorm.DB)) {
	t.Helper()
	for _, target := range testdbs.DBs() {
		t.Run(target.DbType(), func(t *testing.T) {
			fn(t, target.ConnDbName(fmt.Sprintf("db%d_%s", dbSeq.Add(1), t.Name())))
		})
	}
}

var (
	acme   = Actor{TenantID: "tenant-acme"}
	globex = Actor{TenantID: "tenant-globex"}
)

// fakeNotes holds the note ids of each tenant.
type fakeNotes map[string][]string

func (f fakeNotes) NoteIDs(_ context.Context, tenantID string) ([]string, error) {
	return f[tenantID], nil
}

var someNotes = fakeNotes{
	acme.TenantID:   {"a1", "a2", "a3"},
	globex.TenantID: {"g1"},
}

// recorder records every note a scan handed to ScanNote.
type recorder struct {
	mu      sync.Mutex
	scanned []string
}

func (r *recorder) scan(_ context.Context, tenantID, noteID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scanned = append(r.scanned, tenantID+"/"+noteID)
	return nil
}

func (r *recorder) got() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.scanned)
}

// lockedBuffer collects log output written from any goroutine.
type lockedBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// blockingScan holds every note until release is closed or the run is stopped.
func blockingScan(release <-chan struct{}) func(context.Context, string, string) error {
	return func(ctx context.Context, _, _ string) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}
}

// newService builds and starts a Service on db, logging to a temp dir, and
// shuts it down when the test ends.
func newService(t *testing.T, db *gorm.DB, cfg Cfg) *Service {
	t.Helper()
	if cfg.Notes == nil {
		cfg.Notes = someNotes
	}
	if cfg.LogDir == "" {
		cfg.LogDir = t.TempDir()
	}
	svc, err := New(db, cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { shutDown(t, svc) })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return svc
}

func shutDown(t *testing.T, svc *Service) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := svc.ShutDown(ctx); err != nil {
		t.Errorf("ShutDown: %v", err)
	}
}

// waitRun polls the run until cond holds; runs are asynchronous.
func waitRun(t *testing.T, svc *Service, a Actor, id string, cond func(Run) bool) Run {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		r, err := svc.Run(context.Background(), a, id)
		if err != nil {
			t.Fatalf("run %s: %v", id, err)
		}
		if cond(r) {
			return r
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s: condition not met, last seen %+v", id, r)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func hasStatus(want string) func(Run) bool {
	return func(r Run) bool { return r.Status == want }
}

func trigger(t *testing.T, svc *Service, a Actor) (Run, bool) {
	t.Helper()
	r, reused, err := svc.Trigger(context.Background(), a, ScanNotes)
	if err != nil {
		t.Fatalf("trigger for %s: %v", a.TenantID, err)
	}
	return r, reused
}

func TestScanNotesScansTheTenantsNotes(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		rec := &recorder{}
		svc := newService(t, db, Cfg{ScanNote: rec.scan})

		run, reused := trigger(t, svc, acme)
		if reused || run.Job != ScanNotes || run.ID == "" || run.QueuedAt.IsZero() {
			t.Fatalf("got %+v, reused %v; want a new queued run", run, reused)
		}
		done := waitRun(t, svc, acme, run.ID, hasStatus("complete"))

		want := []string{"tenant-acme/a1", "tenant-acme/a2", "tenant-acme/a3"}
		if got := rec.got(); !slices.Equal(got, want) {
			t.Errorf("scanned %v, want %v", got, want)
		}
		if done.StartedAt.IsZero() || done.EndedAt.IsZero() || done.Progress != nil {
			t.Errorf("a finished run: got %+v; want start and end times, no progress", done)
		}
		if done.QueuedAt.Location() != time.UTC {
			t.Errorf("times must be UTC, got %v", done.QueuedAt.Location())
		}

		lines, err := svc.Log(context.Background(), acme, run.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		text := logText(lines)
		for _, want := range []string{
			"scanning notes notes=3",
			"note scanned note=a1 n=1 of=3",
			"note scanned note=a2 n=2 of=3",
			"note scanned note=a3 n=3 of=3",
			"scan finished scanned=3",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("log lacks %q:\n%s", want, text)
			}
		}
	})
}

// progressLog is a tempo.Progress that keeps every state a run publishes, as
// tempo's reporter forwards each change to its sink, where a reader can see it.
type progressLog struct {
	state Progress
	seen  []Progress
}

func (p *progressLog) publish()            { p.seen = append(p.seen, p.state) }
func (p *progressLog) SetTotal(n int64)    { p.state.Total = n; p.publish() }
func (p *progressLog) Set(n int64)         { p.state.Done = n; p.publish() }
func (p *progressLog) SetStage(msg string) { p.state.Stage = msg; p.publish() }

func (p *progressLog) Inc(n int64) int64 {
	p.state.Done += n
	p.publish()
	return p.state.Done
}

// A reader of a run's progress never sees the count of the notes under the
// stage that lists them: the scan publishes its stage before its total.
func TestScanNotesPublishesTheTotalUnderItsStage(t *testing.T) {
	t.Parallel()
	svc := &Service{notes: someNotes, scanNote: (&recorder{}).scan}
	prog := &progressLog{}
	if err := svc.scanNotes(context.Background(), slog.New(slog.DiscardHandler), prog, acme.TenantID); err != nil {
		t.Fatal(err)
	}
	for _, p := range prog.seen {
		if p.Total != 0 && p.Stage != "Scanning notes" {
			t.Errorf("published %+v: a total of notes under another stage", p)
		}
	}
	if want := (Progress{Done: 3, Total: 3, Stage: "Scanning notes"}); prog.state != want {
		t.Errorf("last progress: got %+v, want %+v", prog.state, want)
	}
}

func logText(lines []LogLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Level + " " + l.Message + "\n")
	}
	return b.String()
}

func TestTriggerCoalescesPerTenant(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		release := make(chan struct{})
		svc := newService(t, db, Cfg{ScanNote: blockingScan(release)})

		first, _ := trigger(t, svc, acme)
		running := waitRun(t, svc, acme, first.ID, func(r Run) bool {
			return r.Status == "running" && r.Progress != nil && r.Progress.Total == 3
		})
		if running.Progress.Done != 0 || running.Progress.Stage != "Scanning notes" {
			t.Errorf("progress: got %+v", running.Progress)
		}

		again, reused := trigger(t, svc, acme)
		if !reused || again.ID != first.ID {
			t.Errorf("second trigger: got %s reused %v; want the running run %s", again.ID, reused, first.ID)
		}
		other, reused := trigger(t, svc, globex)
		if reused || other.ID == first.ID {
			t.Errorf("another tenant's trigger coalesced onto acme's run")
		}

		close(release)
		waitRun(t, svc, acme, first.ID, hasStatus("complete"))
		waitRun(t, svc, globex, other.ID, hasStatus("complete"))
		if next, reused := trigger(t, svc, acme); reused || next.ID == first.ID {
			t.Error("a trigger after the run ended must queue a new run")
		}
	})
}

func TestScheduleFiresCoalescePerTenant(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		release := make(chan struct{})
		defer close(release)
		svc := newService(t, db, Cfg{ScanNote: blockingScan(release)})
		fire := fireEnqueuer{svc}

		id, reused, err := fire.AddRaw(ScanNotes, []byte(`{"tenant_id":"tenant-acme"}`))
		if err != nil || reused {
			t.Fatalf("first fire: %v, reused %v", err, reused)
		}
		again, reused, err := fire.AddRaw(ScanNotes, []byte(`{"tenant_id":"tenant-acme"}`))
		if err != nil || !reused || again != id {
			t.Errorf("second fire: got %s reused %v err %v; want the first run %s", again, reused, err, id)
		}
		if _, _, err := fire.AddRaw(ScanNotes, []byte(`{}`)); err == nil {
			t.Error("a fire without a tenant must fail")
		}
	})
}

func TestRunsListsTheTenantsRunsNewestFirst(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{ScanNote: (&recorder{}).scan})
		first, _ := trigger(t, svc, acme)
		waitRun(t, svc, acme, first.ID, hasStatus("complete"))
		second, _ := trigger(t, svc, acme)
		waitRun(t, svc, acme, second.ID, hasStatus("complete"))
		foreign, _ := trigger(t, svc, globex)
		waitRun(t, svc, globex, foreign.ID, hasStatus("complete"))

		runs, err := svc.Runs(context.Background(), acme)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range runs {
			ids = append(ids, r.ID)
		}
		if want := []string{second.ID, first.ID}; !slices.Equal(ids, want) {
			t.Errorf("got %v, want %v", ids, want)
		}
	})
}

func TestCancel(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		release := make(chan struct{})
		defer close(release)
		svc := newService(t, db, Cfg{ScanNote: blockingScan(release), Parallelism: 1})
		ctx := context.Background()

		running, _ := trigger(t, svc, acme)
		waitRun(t, svc, acme, running.ID, hasStatus("running"))
		waiting, _ := trigger(t, svc, globex) // one worker: it waits

		if err := svc.Cancel(ctx, globex, waiting.ID); err != nil {
			t.Fatalf("cancel a waiting run: %v", err)
		}
		waitRun(t, svc, globex, waiting.ID, hasStatus("canceled"))

		if err := svc.Cancel(ctx, acme, running.ID); err != nil {
			t.Fatalf("cancel a running run: %v", err)
		}
		r := waitRun(t, svc, acme, running.ID, hasStatus("canceled"))
		if r.EndedAt.IsZero() {
			t.Error("a canceled run must have an end time")
		}
		if err := svc.Cancel(ctx, acme, running.ID); err != nil {
			t.Errorf("cancel an ended run: got %v, want nil", err)
		}
	})
}

// errInterrupted is how a database driver may fail a query whose context was
// canceled: an error that does not wrap the context's.
var errInterrupted = errors.New("driver: query interrupted")

// stuckNotes is a NoteSource whose listing signals listing, then holds until
// the run is stopped and fails with errInterrupted.
type stuckNotes struct{ listing chan<- struct{} }

func (s stuckNotes) NoteIDs(ctx context.Context, _ string) ([]string, error) {
	s.listing <- struct{}{}
	<-ctx.Done()
	return nil, errInterrupted
}

// A run canceled at any point ends canceled, also when what it was waiting on
// fails with an error that does not wrap the context's: during the listing of
// the notes, and during the work on a note.
func TestCancelEndsCanceledWhateverTheError(t *testing.T) {
	ended := func(r Run) bool { return r.Status != "waiting" && r.Status != "running" }
	t.Run("listing", func(t *testing.T) {
		forEachDB(t, func(t *testing.T, db *gorm.DB) {
			listing := make(chan struct{}, 1)
			svc := newService(t, db, Cfg{Notes: stuckNotes{listing: listing}, ScanNote: (&recorder{}).scan})
			run, _ := trigger(t, svc, acme)
			<-listing
			if err := svc.Cancel(context.Background(), acme, run.ID); err != nil {
				t.Fatal(err)
			}
			if r := waitRun(t, svc, acme, run.ID, ended); r.Status != "canceled" {
				t.Errorf("canceled while listing: got %q, want canceled", r.Status)
			}
		})
	})
	t.Run("note", func(t *testing.T) {
		forEachDB(t, func(t *testing.T, db *gorm.DB) {
			scanning := make(chan struct{}, 1)
			svc := newService(t, db, Cfg{ScanNote: func(ctx context.Context, _, _ string) error {
				select {
				case scanning <- struct{}{}:
				default:
				}
				<-ctx.Done()
				return errInterrupted
			}})
			run, _ := trigger(t, svc, acme)
			<-scanning
			if err := svc.Cancel(context.Background(), acme, run.ID); err != nil {
				t.Fatal(err)
			}
			if r := waitRun(t, svc, acme, run.ID, ended); r.Status != "canceled" {
				t.Errorf("canceled while scanning a note: got %q, want canceled", r.Status)
			}
		})
	})
}

func TestFailingNoteFailsTheRun(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{ScanNote: func(_ context.Context, _, noteID string) error {
			if noteID == "a2" {
				return errors.New("unreadable")
			}
			return nil
		}})
		run, _ := trigger(t, svc, acme)
		waitRun(t, svc, acme, run.ID, hasStatus("failed"))
		lines, err := svc.Log(context.Background(), acme, run.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		if text := logText(lines); !strings.Contains(text, "ERROR") || !strings.Contains(text, "note a2: unreadable") {
			t.Errorf("the log must say why the run failed:\n%s", text)
		}
	})
}

func TestLogTail(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{ScanNote: (&recorder{}).scan})
		run, _ := trigger(t, svc, acme)
		waitRun(t, svc, acme, run.ID, hasStatus("complete"))
		all, err := svc.Log(context.Background(), acme, run.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		last, err := svc.Log(context.Background(), acme, run.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(all) < 2 || len(last) != 1 || last[0] != all[len(all)-1] {
			t.Errorf("tail 1: got %v of %v", last, all)
		}
	})
}

func TestQueueFull(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		release := make(chan struct{})
		defer close(release)
		svc := newService(t, db, Cfg{ScanNote: blockingScan(release), Parallelism: 1, QueueSize: 1})
		running, _ := trigger(t, svc, acme)
		waitRun(t, svc, acme, running.ID, hasStatus("running"))
		trigger(t, svc, globex) // waits, filling the queue
		if _, _, err := svc.Trigger(context.Background(), Actor{TenantID: "tenant-third"}, ScanNotes); !errors.Is(err, ErrQueueFull) {
			t.Errorf("got %v, want ErrQueueFull", err)
		}
	})
}

func TestRunTenantIsolation(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{ScanNote: (&recorder{}).scan})
		ctx := context.Background()
		run, _ := trigger(t, svc, acme)
		waitRun(t, svc, acme, run.ID, hasStatus("complete"))

		for _, id := range []string{run.ID, "not-a-uuid", "00000000-0000-0000-0000-000000000001"} {
			who := globex
			if id != run.ID {
				who = acme
			}
			if _, err := svc.Run(ctx, who, id); !errors.Is(err, ErrRunNotFound) {
				t.Errorf("run %s: got %v, want ErrRunNotFound", id, err)
			}
			if err := svc.Cancel(ctx, who, id); !errors.Is(err, ErrRunNotFound) {
				t.Errorf("cancel %s: got %v, want ErrRunNotFound", id, err)
			}
			if _, err := svc.Log(ctx, who, id, 0); !errors.Is(err, ErrRunNotFound) {
				t.Errorf("log %s: got %v, want ErrRunNotFound", id, err)
			}
		}
		runs, err := svc.Runs(ctx, globex)
		if err != nil || len(runs) != 0 {
			t.Errorf("another tenant lists %v, %v; want none", runs, err)
		}
	})
}

func TestRunsSurviveRestart(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		logDir := t.TempDir()
		svc := newService(t, db, Cfg{ScanNote: (&recorder{}).scan, LogDir: logDir})
		run, _ := trigger(t, svc, acme)
		waitRun(t, svc, acme, run.ID, hasStatus("complete"))
		shutDown(t, svc)

		restarted := newService(t, db, Cfg{LogDir: logDir})
		got, err := restarted.Run(context.Background(), acme, run.ID)
		if err != nil || got.Status != "complete" {
			t.Fatalf("after a restart: got %+v, %v", got, err)
		}
		lines, err := restarted.Log(context.Background(), acme, run.ID, 0)
		if err != nil || len(lines) == 0 {
			t.Errorf("the log must survive a restart: got %d lines, %v", len(lines), err)
		}
	})
}

func TestShutDownStopsARunningRun(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		release := make(chan struct{})
		defer close(release)
		svc := newService(t, db, Cfg{ScanNote: blockingScan(release)})
		run, _ := trigger(t, svc, acme)
		waitRun(t, svc, acme, run.ID, hasStatus("running"))

		shutDown(t, svc)
		if got, err := svc.Run(context.Background(), acme, run.ID); err != nil || got.Status != "canceled" {
			t.Errorf("after shutdown: got %+v, %v; want canceled", got, err)
		}
		if err := svc.ShutDown(context.Background()); err != nil {
			t.Errorf("a second ShutDown: %v", err)
		}
	})
}

func TestSchedules(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx := context.Background()

		created, err := svc.CreateSchedule(ctx, acme, ScanNotes, ScheduleInput{Cron: " 0 3 * * * ", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		if created.Cron != "0 0 3 * * *" || !created.Enabled || created.NextRunAt.IsZero() || created.Job != ScanNotes {
			t.Errorf("created: got %+v; want the 6-field form, enabled, with a next run", created)
		}
		paused, err := svc.CreateSchedule(ctx, acme, ScanNotes, ScheduleInput{Cron: "0 0 4 * * *"})
		if err != nil {
			t.Fatal(err)
		}
		if paused.Enabled || !paused.NextRunAt.IsZero() {
			t.Errorf("a disabled schedule: got %+v; want no next run", paused)
		}

		jobs, err := svc.Jobs(ctx, acme)
		if err != nil {
			t.Fatal(err)
		}
		if len(jobs) != 1 || jobs[0].Name != ScanNotes || len(jobs[0].Schedules) != 2 ||
			jobs[0].Schedules[0].ID != created.ID {
			t.Fatalf("jobs: got %+v", jobs)
		}
		foreignJobs, err := svc.Jobs(ctx, globex)
		if err != nil || len(foreignJobs[0].Schedules) != 0 {
			t.Errorf("another tenant sees schedules: %+v, %v", foreignJobs, err)
		}

		cron, on := "*/5 * * * *", true
		updated, err := svc.UpdateSchedule(ctx, acme, ScanNotes, paused.ID, SchedulePatch{Cron: &cron, Enabled: &on})
		if err != nil {
			t.Fatal(err)
		}
		if updated.Cron != "0 */5 * * * *" || !updated.Enabled || updated.CreatedAt != paused.CreatedAt {
			t.Errorf("updated: got %+v", updated)
		}
		off := false
		if kept, err := svc.UpdateSchedule(ctx, acme, ScanNotes, paused.ID, SchedulePatch{Enabled: &off}); err != nil ||
			kept.Cron != "0 */5 * * * *" || kept.Enabled {
			t.Errorf("a patch of enabled only: got %+v, %v", kept, err)
		}

		if err := svc.DeleteSchedule(ctx, acme, ScanNotes, created.ID); err != nil {
			t.Fatal(err)
		}
		if err := svc.DeleteSchedule(ctx, acme, ScanNotes, created.ID); !errors.Is(err, ErrScheduleNotFound) {
			t.Errorf("delete twice: got %v, want ErrScheduleNotFound", err)
		}
	})
}

func TestScheduleTenantIsolation(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx := context.Background()
		sc, err := svc.CreateSchedule(ctx, acme, ScanNotes, ScheduleInput{Cron: "0 3 * * *", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		on := true
		for _, id := range []string{sc.ID, "not-a-uuid", "00000000-0000-0000-0000-000000000001"} {
			if _, err := svc.UpdateSchedule(ctx, globex, ScanNotes, id, SchedulePatch{Enabled: &on}); !errors.Is(err, ErrScheduleNotFound) {
				t.Errorf("update %s from another tenant: got %v, want ErrScheduleNotFound", id, err)
			}
			if err := svc.DeleteSchedule(ctx, globex, ScanNotes, id); !errors.Is(err, ErrScheduleNotFound) {
				t.Errorf("delete %s from another tenant: got %v, want ErrScheduleNotFound", id, err)
			}
		}
		if _, err := svc.UpdateSchedule(ctx, acme, ScanNotes, sc.ID, SchedulePatch{}); err != nil {
			t.Errorf("the owner's schedule must be untouched: %v", err)
		}
	})
}

func TestScheduleValidation(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx := context.Background()
		for _, cron := range []string{
			"", "  ", "not a cron", "* * * * * *", "*/10 * * * * *", "* * * * * * 2030",
			// the year field takes 1970 to 2261 only
			"0 0 3 * * * 1969", "0 0 3 * * * 2262", "0 0 3 * * * 3941",
			strings.Repeat("1", MaxCronLen+1),
		} {
			var verr *ValidationError
			if _, err := svc.CreateSchedule(ctx, acme, ScanNotes, ScheduleInput{Cron: cron}); !errors.As(err, &verr) || verr.Field != "cron" {
				t.Errorf("create with cron %q: got %v, want a ValidationError on cron", cron, err)
			}
		}
		sc, err := svc.CreateSchedule(ctx, acme, ScanNotes, ScheduleInput{Cron: "0 3 * * *"})
		if err != nil {
			t.Fatal(err)
		}
		bad := "* * * * * *"
		var verr *ValidationError
		if _, err := svc.UpdateSchedule(ctx, acme, ScanNotes, sc.ID, SchedulePatch{Cron: &bad}); !errors.As(err, &verr) {
			t.Errorf("update to an every-second cron: got %v, want a ValidationError", err)
		}

		for range MaxSchedulesPerJob - 1 {
			if _, err := svc.CreateSchedule(ctx, acme, ScanNotes, ScheduleInput{Cron: "0 3 * * *"}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := svc.CreateSchedule(ctx, acme, ScanNotes, ScheduleInput{Cron: "0 3 * * *"}); !errors.Is(err, ErrTooManySchedules) {
			t.Errorf("one schedule too many: got %v, want ErrTooManySchedules", err)
		}
		if _, err := svc.CreateSchedule(ctx, globex, ScanNotes, ScheduleInput{Cron: "0 3 * * *"}); err != nil {
			t.Errorf("the cap is per tenant: %v", err)
		}
	})
}

// A cron whose years have all passed never fires again. An enabled schedule of
// it is a ValidationError, on create, on enable and on a cron change, and the
// failed call stores nothing; a disabled one is stored.
func TestEnabledScheduleMustFireAgain(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx := context.Background()
		const past = "0 0 3 * * * 2020"

		var verr *ValidationError
		if _, err := svc.CreateSchedule(ctx, acme, ScanNotes, ScheduleInput{Cron: past, Enabled: true}); !errors.As(err, &verr) ||
			verr.Field != "cron" {
			t.Errorf("create enabled with past years: got %v, want a ValidationError on cron", err)
		}
		paused, err := svc.CreateSchedule(ctx, acme, ScanNotes, ScheduleInput{Cron: past})
		if err != nil {
			t.Fatalf("create disabled with past years: %v", err)
		}
		on := true
		verr = nil
		if _, err := svc.UpdateSchedule(ctx, acme, ScanNotes, paused.ID, SchedulePatch{Enabled: &on}); !errors.As(err, &verr) ||
			verr.Field != "enabled" {
			t.Errorf("enable with past years: got %v, want a ValidationError on enabled", err)
		}
		live, err := svc.CreateSchedule(ctx, acme, ScanNotes, ScheduleInput{Cron: "0 3 * * *", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		cron := past
		verr = nil
		if _, err := svc.UpdateSchedule(ctx, acme, ScanNotes, live.ID, SchedulePatch{Cron: &cron}); !errors.As(err, &verr) ||
			verr.Field != "cron" {
			t.Errorf("change an enabled schedule to past years: got %v, want a ValidationError on cron", err)
		}

		jobs, err := svc.Jobs(ctx, acme)
		if err != nil {
			t.Fatal(err)
		}
		got := jobs[0].Schedules
		if len(got) != 2 || got[0].ID != paused.ID || got[0].Enabled || got[0].Cron != past ||
			got[1].ID != live.ID || !got[1].Enabled || got[1].Cron != "0 0 3 * * *" || got[1].NextRunAt.IsZero() {
			t.Errorf("the failed calls must change nothing: got %+v", got)
		}
	})
}

// A schedule stored enabled whose dates have all passed since it was saved, as
// after a restart past its last year, does not stop Start: the scheduler skips
// it. It shows enabled with no next run, and a patch that leaves it enabled,
// even an empty one, is a ValidationError that changes nothing: on cron when
// the patch sets a cron that has also passed, else on enabled. Such a patch is
// refused before the scheduler is touched, so the scheduler logs no error
// trying to restore the expired schedule. Disabling it, or giving it a cron
// that fires again, clears it.
func TestExpiredEnabledScheduleAtStart(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		const past = "0 0 3 * * * 2020"
		store, err := dbschedule.New(db)
		if err != nil {
			t.Fatal(err)
		}
		params, err := paramsFor(acme.TenantID)
		if err != nil {
			t.Fatal(err)
		}
		// written straight to the store: the API refuses to save it enabled
		var ids [2]string
		for i := range ids {
			now := time.Now()
			sch := schedule.Schedule{
				ID: uuid.New(), TaskName: ScanNotes, Cron: past, Params: params, Enabled: true, CreatedAt: now, UpdatedAt: now,
			}
			if err := store.Save(ctx, sch); err != nil {
				t.Fatal(err)
			}
			ids[i] = sch.ID.String()
		}
		expired, renewed := ids[0], ids[1]

		errLog := &lockedBuffer{}
		logger := slog.New(slog.NewTextHandler(errLog, &slog.HandlerOptions{Level: slog.LevelError}))
		svc := newService(t, db, Cfg{Logger: logger}) // fails the test when Start fails
		get := func(id string) Schedule {
			t.Helper()
			jobs, err := svc.Jobs(ctx, acme)
			if err != nil {
				t.Fatal(err)
			}
			for _, sc := range jobs[0].Schedules {
				if sc.ID == id {
					return sc
				}
			}
			t.Fatalf("schedule %s is missing", id)
			return Schedule{}
		}
		for _, id := range ids {
			if got := get(id); !got.Enabled || got.Cron != past || !got.NextRunAt.IsZero() {
				t.Errorf("after Start: got %+v, want it enabled with no next run", got)
			}
		}

		on := true
		alsoPast := "0 0 4 * * * 2021"
		for _, tc := range []struct {
			patch SchedulePatch
			field string
		}{
			{patch: SchedulePatch{}, field: "enabled"},
			{patch: SchedulePatch{Enabled: &on}, field: "enabled"},
			{patch: SchedulePatch{Cron: &alsoPast}, field: "cron"},
			{patch: SchedulePatch{Cron: &alsoPast, Enabled: &on}, field: "cron"},
		} {
			var verr *ValidationError
			if _, err := svc.UpdateSchedule(ctx, acme, ScanNotes, expired, tc.patch); !errors.As(err, &verr) || verr.Field != tc.field {
				t.Errorf("patch %+v leaving it enabled: got %v, want a ValidationError on %s", tc.patch, err, tc.field)
			}
		}
		if got := get(expired); !got.Enabled || got.Cron != past {
			t.Errorf("the failed patches must change nothing: got %+v", got)
		}
		if logged := errLog.String(); logged != "" {
			t.Errorf("the failed patches must not reach the scheduler, which logged:\n%s", logged)
		}

		off := false
		got, err := svc.UpdateSchedule(ctx, acme, ScanNotes, expired, SchedulePatch{Enabled: &off})
		if err != nil || got.Enabled || got.Cron != past || !got.NextRunAt.IsZero() {
			t.Errorf("disable: got %+v, %v, want it disabled and kept", got, err)
		}
		cron := "0 3 * * *"
		got, err = svc.UpdateSchedule(ctx, acme, ScanNotes, renewed, SchedulePatch{Cron: &cron})
		if err != nil || !got.Enabled || got.Cron != "0 0 3 * * *" || got.NextRunAt.IsZero() {
			t.Errorf("new cron: got %+v, %v, want it enabled with a next run", got, err)
		}
	})
}

func TestValidateCronNormalizes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want string }{
		{in: "0 3 * * *", want: "0 0 3 * * *"},
		{in: " 0  */15 * * 1-5 ", want: "0 0 */15 * * 2-6"},
		{in: "30 0 9 * * MON-FRI", want: "30 0 9 * * MON-FRI"},
		{in: "30 0  9 * * MON-FRI", want: "30 0 9 * * MON-FRI"},
		{in: "30\t0 9 * * MON-FRI", want: "30 0 9 * * MON-FRI"},
		{in: "30 0 9\u00a0* * MON-FRI", want: "30 0 9 * * MON-FRI"},
		// the optional 7th field, the year, is kept, past years too
		{in: "0 0 3 * * * 2030", want: "0 0 3 * * * 2030"},
		{in: "0 0 3 * *  ?  2027-2030", want: "0 0 3 * * ? 2027-2030"},
		{in: "0 0 3 * * * 2020", want: "0 0 3 * * * 2020"},
		{in: "0 0 3 * * * 2261", want: "0 0 3 * * * 2261"},
		{in: "0 0 3 * * * *", want: "0 0 3 * * * *"},
		{in: "0 0 3 * * * ?", want: "0 0 3 * * * ?"},
		{in: "0 0 3 * * * 2027/2", want: "0 0 3 * * * 2027/2"},
	} {
		got, err := validateCron(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("validateCron(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

// The scheduler keeps fire times as int64 Unix nanoseconds, which end on
// 2262-04-11: a later time wraps around to one in 1678 to 2262. So the year
// field takes years up to 2261, the last one whose every fire time fits, and
// refuses a later one anywhere in it, 2262 included, also at the end of a range
// that starts earlier, since its later fires would wrap. A step with no end is
// taken when its start is: go-quartz fills it up to 3940, as it does `*`, so
// its fires after 2261 wrap as those of `*` do. A taken year fires when it
// names, from its first fire to its last, 2261-12-31 at most, and never again
// after that.
func TestValidateCronYearRange(t *testing.T) {
	t.Parallel()
	for _, year := range []string{
		"2262", "2263", "3940", "2262-2300", "2259-2262", "2030,2262", "2259-2262/2", "2262/2", "2262-2263/1",
	} {
		var verr *ValidationError
		if _, err := validateCron("0 0 3 * * * " + year); !errors.As(err, &verr) || verr.Field != "cron" {
			t.Errorf("year %q: got %v, want a ValidationError on cron", year, err)
		}
	}
	from := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	lastDay := time.Date(2261, 12, 30, 3, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		year  string
		first time.Time // the first fire after from
		last  bool      // whether its last fire is on 2261-12-31: no fire follows it
	}{
		{year: "2261", first: time.Date(2261, 1, 1, 3, 0, 0, 0, time.UTC), last: true},
		{year: "2027-2261", first: time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC), last: true},
		{year: "2030,2261", first: time.Date(2030, 1, 1, 3, 0, 0, 0, time.UTC), last: true},
		{year: "2259-2261/2", first: time.Date(2259, 1, 1, 3, 0, 0, 0, time.UTC), last: true},
		{year: "2027/2", first: time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)},
		{year: "2027/300", first: time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)},
		{year: "2261/1", first: time.Date(2261, 1, 1, 3, 0, 0, 0, time.UTC)},
		// a step from `*` starts at 1970: 2030 is the first year of it to come
		{year: "*/5", first: time.Date(2030, 1, 1, 3, 0, 0, 0, time.UTC)},
		{year: "*", first: time.Date(2026, 6, 16, 3, 0, 0, 0, time.UTC)},
		{year: "?", first: time.Date(2026, 6, 16, 3, 0, 0, 0, time.UTC)},
	} {
		cron, err := validateCron("0 0 3 * * * " + tc.year)
		if err != nil {
			t.Errorf("year %q: got %v, want it valid", tc.year, err)
			continue
		}
		if got, err := nextFire(cron, from); err != nil || !got.Equal(tc.first) {
			t.Errorf("year %q: first fire after %v = %v, %v; want %v", tc.year, from, got, err, tc.first)
		}
		if !tc.last {
			continue
		}
		last, err := nextFire(cron, lastDay)
		if want := lastDay.AddDate(0, 0, 1); err != nil || !last.Equal(want) {
			t.Errorf("year %q: fire after %v = %v, %v; want %v", tc.year, lastDay, last, err, want)
		}
		if got, err := nextFire(cron, last); !errors.Is(err, quartz.ErrTriggerExpired) {
			t.Errorf("year %q: fire after %v = %v, %v; want none", tc.year, last, got, err)
		}
	}
}

// A day of the month and a month that never occur together, as 30 February or
// 31 April, never fire: go-quartz would fire on a day of the next month
// instead. 29 February occurs in leap years only, so a cron that names no
// other date needs a year field that takes a leap year. One that names a real
// date fires on it.
func TestValidateCronDatesExist(t *testing.T) {
	t.Parallel()
	for _, cron := range []string{
		"0 0 0 30 2 ?", "0 0 0 31 2 ?", "0 0 0 30,31 FEB ?", "0 0 0 30-31 2 ?", "0 0 0 31 4 ?",
		"0 0 0 31 APR,JUN,SEP,NOV ?", "0 0 0 31 4-6/2 ?", "0 0 0 30/2 2 ?", "0 0 30 2 *",
		"0 0 0 29 2 ? 2261", "0 0 0 29 2 ? 2100", "0 0 0 29 2 ? 2027", "0 0 0 29 2 ? 2025-2027",
		"0 0 0 29-31 2 ? 2100", "0 0 0 29 2 ? 2100,2200", "0 0 0 29 2 ? 2101/4",
		// a step from `*` starts at 1970: 1970, 1974, ... are never leap years
		"0 0 0 29 2 ? */4",
	} {
		var verr *ValidationError
		if _, err := validateCron(cron); !errors.As(err, &verr) || verr.Field != "cron" {
			t.Errorf("%q: got %v, want a ValidationError on cron", cron, err)
		}
	}
	from := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		cron  string
		first time.Time // the first fire after from; zero to skip the check
	}{
		{cron: "0 0 0 29 2 ? 2028", first: time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)},
		{cron: "0 0 0 29 2 ? 2096-2104", first: time.Date(2096, 2, 29, 0, 0, 0, 0, time.UTC)},
		{cron: "0 0 0 29 2 ? 2028/4", first: time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)},
		{cron: "0 0 0 29-31 1,2 ?", first: time.Date(2027, 1, 29, 0, 0, 0, 0, time.UTC)},
		{cron: "0 0 0 L 2 ?", first: time.Date(2027, 2, 28, 0, 0, 0, 0, time.UTC)},
		{cron: "0 0 0 30 * ?", first: time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)},
		{cron: "0 0 0 ? 2 MON", first: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)},
		// a past leap year is valid: such a cron never fires again (see expired)
		{cron: "0 0 0 29 2 ? 2024"},
		// From a year that is not a leap year, go-quartz fires these on a 1
		// March first (see validateCron), so their fire is not checked here.
		{cron: "0 0 0 29 2 ?"},
		{cron: "0 0 0 31 4,5 ?"},
	} {
		cron, err := validateCron(tc.cron)
		if err != nil {
			t.Errorf("%q: got %v, want it valid", tc.cron, err)
			continue
		}
		if tc.first.IsZero() {
			continue
		}
		if got, err := nextFire(cron, from); err != nil || !got.Equal(tc.first) {
			t.Errorf("%q: first fire after %v = %v, %v; want %v", tc.cron, from, got, err, tc.first)
		}
	}
}

// The quartz parser refuses a number out of its field's range alone, but takes
// it in a list and fires it at another time: month 0 in the December before,
// day 0 on the last day of the month before, minute 60 at minute 0 of the next
// hour, hour 25 at 1:00 of the next day, day of the week 8 on Sunday, and day
// of the week 0 once on a Saturday, then never again. validateCron refuses one
// in a list of any field, low or high, with or without numbers in range beside
// it.
func TestValidateCronListOutOfRange(t *testing.T) {
	t.Parallel()
	for _, cron := range []string{
		// the seconds field takes one number only, so it has no list
		"0,60 0 0 * * ?",
		"0 0,60 0 * * ?", "0 60,61 0 * * ?", "0,60 0 * * *",
		"0 0 0,24 * * ?", "0 0 24,25 * * ?", "0 0,24 * * *",
		"0 0 0 1 0,0 ?", "0 0 * 0,0 0", "0 0 0 1 0,1 ?", "0 0 0 L 0,1 ?", "0 0 0 1 1,13 ?", "0 0 0 1 JAN,13 ?",
		"0 0 0 0,0 * ?", "0 0 0 0,1 * ?", "0 0 0 1,32 * ?", "0 0 0 32,33 * ?",
		"0 0 0 ? * 0,1", "0 0 0 ? * 1,8", "0 0 0 ? * SUN,8", "0 0 0 ? * 8,9", "0 0 * * 8,9",
		"0 0 3 * * ? 1969,2030", "0 0 3 * * ? 2030,2262", "0 0 0 29 2 ? 1904,2027",
	} {
		var verr *ValidationError
		if _, err := validateCron(cron); !errors.As(err, &verr) || verr.Field != "cron" {
			t.Errorf("%q: got %v, want a ValidationError on cron", cron, err)
		}
	}
	for _, cron := range []string{
		"0 0,59 0,23 * * ?", "0 0 0 1,31 1,12 ?", "0 0 0 1 JAN,DEC ?", "0 0 3 * * ? 1970,2261",
		"0 0 0 ? * 1,7", "0 0 0 ? * SUN,SAT", "0 0 0 ? * 6L", "0 0 0 ? * 6#3", "0 0 * * 0,7",
	} {
		if _, err := validateCron(cron); err != nil {
			t.Errorf("%q: got %v, want it valid", cron, err)
		}
	}
}

// nextFire is when cron, a stored form, fires next after from in UTC, as the
// scheduler computes it.
func nextFire(cron string, from time.Time) (time.Time, error) {
	trigger, err := quartz.NewCronTriggerWithLoc(schedule.NormalizeCron(cron), time.UTC)
	if err != nil {
		return time.Time{}, err
	}
	next, err := trigger.NextFireTime(from.UnixNano())
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(0, next).UTC(), nil
}

func TestUnknownJob(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx := context.Background()
		on := true
		if _, _, err := svc.Trigger(ctx, acme, "nope"); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("trigger: got %v", err)
		}
		if _, err := svc.CreateSchedule(ctx, acme, "nope", ScheduleInput{Cron: "0 3 * * *"}); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("create schedule: got %v", err)
		}
		if _, err := svc.UpdateSchedule(ctx, acme, "nope", "x", SchedulePatch{Enabled: &on}); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("update schedule: got %v", err)
		}
		if err := svc.DeleteSchedule(ctx, acme, "nope", "x"); !errors.Is(err, ErrJobNotFound) {
			t.Errorf("delete schedule: got %v", err)
		}
		// a schedule of one job is not found under another name
		sc, err := svc.CreateSchedule(ctx, acme, ScanNotes, ScheduleInput{Cron: "0 3 * * *"})
		if err != nil {
			t.Fatal(err)
		}
		svc.defs = append(svc.defs, definition{name: "other"})
		if err := svc.DeleteSchedule(ctx, acme, "other", sc.ID); !errors.Is(err, ErrScheduleNotFound) {
			t.Errorf("delete under another job: got %v, want ErrScheduleNotFound", err)
		}
	})
}

// TestNoTenantFailsClosed checks a call without a tenant is refused instead of
// reaching every tenant's runs.
func TestNoTenantFailsClosed(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		svc := newService(t, db, Cfg{})
		ctx := context.Background()
		none := Actor{}
		on := true
		checks := map[string]error{}
		_, _, checks["trigger"] = svc.Trigger(ctx, none, ScanNotes)
		_, checks["runs"] = svc.Runs(ctx, none)
		_, checks["run"] = svc.Run(ctx, none, "x")
		checks["cancel"] = svc.Cancel(ctx, none, "x")
		_, checks["log"] = svc.Log(ctx, none, "x", 0)
		_, checks["jobs"] = svc.Jobs(ctx, none)
		_, checks["create schedule"] = svc.CreateSchedule(ctx, none, ScanNotes, ScheduleInput{Cron: "0 3 * * *"})
		_, checks["update schedule"] = svc.UpdateSchedule(ctx, none, ScanNotes, "x", SchedulePatch{Enabled: &on})
		checks["delete schedule"] = svc.DeleteSchedule(ctx, none, ScanNotes, "x")
		for name, err := range checks {
			if !errors.Is(err, ErrNoTenant) {
				t.Errorf("%s: got %v, want ErrNoTenant", name, err)
			}
		}
	})
}

func TestNewRequiresItsDependencies(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		for name, tc := range map[string]struct {
			db  *gorm.DB
			cfg Cfg
		}{
			"db":     {cfg: Cfg{Notes: someNotes, LogDir: t.TempDir()}},
			"notes":  {db: db, cfg: Cfg{LogDir: t.TempDir()}},
			"logDir": {db: db, cfg: Cfg{Notes: someNotes}},
		} {
			if _, err := New(tc.db, tc.cfg); err == nil {
				t.Errorf("without %s: want an error", name)
			}
		}
		// a ShutDown without Start does nothing
		svc, err := New(db, Cfg{Notes: someNotes, LogDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.ShutDown(context.Background()); err != nil {
			t.Errorf("ShutDown without Start: %v", err)
		}
	})
}

func TestScanNoteStub(t *testing.T) {
	if err := scanNoteStub(context.Background(), "t", "n"); err != nil {
		t.Errorf("stub: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := scanNoteStub(ctx, "t", "n"); !errors.Is(err, context.Canceled) {
		t.Errorf("stub on a canceled context: got %v", err)
	}
}
