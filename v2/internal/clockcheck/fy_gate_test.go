package clockcheck_test

// Test writer file for chunk M4-C16-T (27 s13 CLK-020; 07 s6.15 steps 1, 4, 5; 27 s6.2 maint row).
// CLK-020 is a component test: the real maint.Job runs with a real clockcheck.Checker whose answer is
// fixed by a local httptest server (SKEWED) or by a server without a Date header (offline). The
// maintenance job lives in core/maint, so this file imports it from the external test package; the
// layer test (paths PTH-005) reads non-test imports only, so this does not change the layer rule.
//
// No compile stubs: every symbol used here exists in the current code.

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/core/maint"
	"aam/internal/notify"
	"aam/internal/source"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

const (
	fygTarget    = "cloud"
	fygPrevFY    = "FY25-26" // previous FY while now is in FY26-27
	fygCurFolder = "FY26-27"
	fygFY01      = "AAM-FY-01"
	fygClk03     = "AAM-CLK-03"
)

// fygNotifier records what maintenance raises. It satisfies maint.MaintNotifier.
type fygNotifier struct {
	raised []notify.Event
}

var _ maint.MaintNotifier = (*fygNotifier)(nil)

func (n *fygNotifier) Raise(_ context.Context, ev notify.Event) error {
	n.raised = append(n.raised, ev)
	return nil
}

func (n *fygNotifier) CloseKey(_ context.Context, _, _ string) error { return nil }

func (n *fygNotifier) CloseFor(_ context.Context, _, _ string, _ []string, _ string) ([]string, error) {
	return nil, nil
}

// fygSource adapts the real source.CreateFYFolder to maint.MaintSourceFS.
type fygSource struct{}

var _ maint.MaintSourceFS = fygSource{}

func (fygSource) CreateFYFolder(parent string, f fy.FY, now time.Time) (source.CreateResult, error) {
	return source.CreateFYFolder(parent, f, now)
}

// fygRig is one maintenance job on a temporary AAM environment, fy mode, with the given checker.
type fygRig struct {
	t   *testing.T
	env *tempenv.Env
	cfg config.Config
	src string
	ntf *fygNotifier
	job *maint.Job
}

func fygNewRig(t *testing.T, start time.Time, checker *clockcheck.Checker) *fygRig {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: start})
	cfg := config.Default()
	cfg.Source.Mode = "fy"
	cfg.Source.Path = t.TempDir()
	r := &fygRig{t: t, env: env, cfg: cfg, src: cfg.Source.Path, ntf: &fygNotifier{}}
	r.job = maint.New(maint.Deps{
		Store:    env.DB,
		Notify:   r.ntf,
		Clock:    checker,
		Source:   fygSource{},
		Config:   func() *config.Config { return &r.cfg },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		DiskFree: func(string) (int64, error) { return 64 << 30, nil },
		Purge:    func(string, time.Duration, time.Time) ([]string, error) { return nil, nil },
	})
	return r
}

// run sets the fake clock to at and runs one maintenance row.
func (r *fygRig) run(at time.Time) maint.Result {
	r.t.Helper()
	r.env.Clock.Set(at)
	return r.job.Run(context.Background(), store.Run{Job: "maintenance", ScheduledFor: at})
}

// seedInstalled puts installed_at well before FY26-27 so FY25-26 is not install-floor retired.
func (r *fygRig) seedInstalled() {
	r.t.Helper()
	ctx := context.Background()
	at := time.Date(2024, 6, 1, 9, 0, 0, 0, ist)
	if err := r.env.DB.Write(ctx, func(tx *store.Tx) error { return tx.SetTime(ctx, store.KeyInstalledAt, at) }); err != nil {
		r.t.Fatalf("seed installed_at: %v", err)
	}
}

// seedActivePrev writes FY25-26 as active for the target, with its final deadline 2026-04-30.
func (r *fygRig) seedActivePrev() {
	r.t.Helper()
	ctx := context.Background()
	if err := r.env.DB.SetSetting(ctx, store.KeyFYState(fygTarget, fygPrevFY), "active"); err != nil {
		r.t.Fatalf("seed fy_state: %v", err)
	}
	if err := r.env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyFYActiveSince(fygTarget, fygPrevFY), time.Date(2026, 4, 1, 0, 0, 0, 0, ist))
	}); err != nil {
		r.t.Fatalf("seed fy_active_since: %v", err)
	}
	if err := r.env.DB.SetSetting(ctx, store.KeyFinalDeadline(fygTarget, fygPrevFY), "2026-04-30"); err != nil {
		r.t.Fatalf("seed final_deadline: %v", err)
	}
}

// seedHistoryRun inserts a SUCCESS weekly_report row started at started. It is a run that the clock
// check reads as the newest run start, but it is not a backup pass, so it is no good run for FY25-26
// and the deadline hold would fire if the gate allowed it.
func (r *fygRig) seedHistoryRun(started time.Time) {
	r.t.Helper()
	ctx := context.Background()
	if err := r.env.DB.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{
			Job: "weekly_report", Trigger: "scheduled", Status: "QUEUED",
			ScheduledFor: started, AppVersion: "test",
		})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: started, BootID: "boot", PID: 1}); err != nil {
			return err
		}
		return tx.Finish(ctx, id, store.Terminal{Status: "SUCCESS", EndedAt: started.Add(time.Minute)})
	}); err != nil {
		r.t.Fatalf("seed history run: %v", err)
	}
}

// setting reads a settings key, empty when unset.
func (r *fygRig) setting(key string) string {
	r.t.Helper()
	v, _, err := r.env.DB.GetSetting(context.Background(), key)
	if err != nil {
		r.t.Fatalf("get %s: %v", key, err)
	}
	return v
}

// fygFolders lists the directories created under the source path.
func fygFolders(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	var names []string
	for _, e := range ents {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names
}

// fygStepNames returns the names of the steps the job executed, in order.
func fygStepNames(res maint.Result) []string {
	var names []string
	for _, s := range res.Steps {
		names = append(names, s.Name)
	}
	return names
}

// fygRaisedFY01 counts AAM-FY-01 raises.
func fygRaisedFY01(n *fygNotifier) int {
	c := 0
	for _, ev := range n.raised {
		if ev.Code == fygFY01 {
			c++
		}
	}
	return c
}

// CLK-020 (SKEWED sub-case): on a SKEWED clock maintenance skips the FY folder step (fyOK false) and the
// previous-FY deadline step (deadlineOK false), so no folder is created, no AAM-FY-01 is raised, the
// FY state stays active, and the run is FAILED with AAM-CLK-03. The day is after the deadline, so a
// deadline step that ran would hold the FY.
func TestCLK020_SkewedClockSkipsFYActions(t *testing.T) {
	now := time.Date(2026, 5, 1, 6, 0, 0, 0, ist)
	server := tlsServerForDate(t, now.Add(2*time.Hour))
	r := fygNewRig(t, now, checkerOn(server))
	r.seedInstalled()
	r.seedActivePrev()

	res := r.run(now)

	if res.Clock.Kind != clockcheck.KindSkewed {
		t.Fatalf("clock kind %q (skew %d s), want SKEWED", res.Clock.Kind, res.Clock.SkewS)
	}
	if res.Status != "FAILED" || res.Fault != fygClk03 {
		t.Errorf("status %q fault %q, want FAILED %s", res.Status, res.Fault, fygClk03)
	}
	if got := fygStepNames(res); !reflect.DeepEqual(got, []string{"clock", "db_backup"}) {
		t.Errorf("executed steps %v, want [clock db_backup]: retention, fy_folders and fy_deadline skipped)", got)
	}
	if got := fygFolders(t, r.src); len(got) != 0 {
		t.Errorf("folders %v created on a SKEWED clock, want none (fyOK false)", got)
	}
	if n := fygRaisedFY01(r.ntf); n != 0 {
		t.Errorf("%d AAM-FY-01 raised on a SKEWED clock, want 0 (deadlineOK false, no OnDeadline)", n)
	}
	if st := r.setting(store.KeyFYState(fygTarget, fygPrevFY)); st != "active" {
		t.Errorf("fy_state = %q, want active (no OnDeadline decision)", st)
	}
}

// CLK-020 (forward-suspect sub-case): an offline clock that is more than ClockForwardOfflineLimit (8 d)
// ahead of the newest run start is ForwardSuspect. Maintenance skips FY folders and the deadline step
// (both gates false), ends SUCCESS (27 s6.2: skip both, end SUCCESS, log WARN), and raises nothing. The retention purge is skipped too
// (R2-3: it needs a clock confirmed by internet time).
func TestCLK020_ForwardSuspectSkipsFYActions(t *testing.T) {
	now := time.Date(2026, 5, 1, 6, 0, 0, 0, ist)
	r := fygNewRig(t, now, offlineChecker(t))
	r.seedInstalled()
	r.seedActivePrev()
	// Newest run start 30 days before now: now is far past last + 8 d.
	r.seedHistoryRun(time.Date(2026, 4, 1, 6, 0, 0, 0, ist))

	res := r.run(now)

	if res.Clock.Kind != clockcheck.KindUnverified || !res.Clock.ForwardSuspect {
		t.Fatalf("clock kind %q forward_suspect %v, want UNVERIFIED with ForwardSuspect (fixture)", res.Clock.Kind, res.Clock.ForwardSuspect)
	}
	if res.Status != "SUCCESS" || res.Fault != "" {
		t.Errorf("status %q fault %q, want SUCCESS with no fault", res.Status, res.Fault)
	}
	if got := fygStepNames(res); !reflect.DeepEqual(got, []string{"clock", "db_backup"}) {
		t.Errorf("executed steps %v, want [clock db_backup]: retention (R2-3: needs a confirmed clock), fy_folders and fy_deadline skipped", got)
	}
	if got := fygFolders(t, r.src); len(got) != 0 {
		t.Errorf("folders %v created on a forward-suspect clock, want none (fyOK false)", got)
	}
	if n := fygRaisedFY01(r.ntf); n != 0 {
		t.Errorf("%d AAM-FY-01 raised on a forward-suspect clock, want 0 (deadlineOK false, no OnDeadline)", n)
	}
	if st := r.setting(store.KeyFYState(fygTarget, fygPrevFY)); st != "active" {
		t.Errorf("fy_state = %q, want active (no OnDeadline decision)", st)
	}
}

// CLK-020 control (non-vacuity): the same fixture with recent offline history (2 d before now) is not
// suspect and is plausible (same or next FY, within the forward limit). Both gates are true, so the
// folder is created and the deadline step holds FY25-26 with one AAM-FY-01. Without this control the
// two sub-cases above could pass for a reason unrelated to the gate.
func TestCLK020_ControlPlausibleOfflineRunsFYActions(t *testing.T) {
	now := time.Date(2026, 5, 1, 6, 0, 0, 0, ist)
	r := fygNewRig(t, now, offlineChecker(t))
	r.seedInstalled()
	r.seedActivePrev()
	r.seedHistoryRun(time.Date(2026, 4, 29, 6, 0, 0, 0, ist))

	res := r.run(now)

	if res.Clock.Kind != clockcheck.KindUnverified || res.Clock.ForwardSuspect || !res.Clock.Plausible {
		t.Fatalf("clock %+v, want UNVERIFIED, not suspect, plausible (fixture)", res.Clock)
	}
	if res.Status != "SUCCESS" {
		t.Errorf("status %q fault %q, want SUCCESS", res.Status, res.Fault)
	}
	if got := fygFolders(t, r.src); !reflect.DeepEqual(got, []string{fygCurFolder}) {
		t.Errorf("folders = %v, want [%s] (fyOK true)", got, fygCurFolder)
	}
	if n := fygRaisedFY01(r.ntf); n != 1 {
		t.Errorf("%d AAM-FY-01 raised, want 1 (deadlineOK true, FY25-26 held past 2026-04-30)", n)
	}
}

// tlsServerForDate serves TLS with a fixed Date header, so the checker sees a server clock at date.
func tlsServerForDate(t *testing.T, date time.Time) *httptest.Server {
	t.Helper()
	return tlsServer(t, dateHandler(dateValue(date)))
}
