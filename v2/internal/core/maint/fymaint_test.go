package maint

// Test writer file for chunk M4-C12-T (07 s6.15 steps 4-5, s6.15.6, s3.2; 05 s6.4, s6.5, s6.7).
// Test IDs: RUN-308, RUN-309, RUN-311..RUN-318. RUN-303b and the SKEWED-clock gate sub-cases are
// added here because the clock gate (07 s6.15 steps 4 and 5) is part of the same maintenance rules.
//
// COMPILE STUBS: the block marked "COMPILE STUBS" below is a compile-only stand-in for the API that
// spec 07 s3.2 and s6.15.6 define. It returns zero values, so every test in this file fails on its
// assertions until the real maint.go and fyactions.go land. Delete the stub block when they do.

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/notify"
	"aam/internal/source"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

const (
	mtTarget = "cloud"
	// mtPrevFY is the previous FY while now is in FY26-27 (2026-04-01..2027-03-31).
	mtPrevFY = "FY25-26"
	mtFY01   = "AAM-FY-01"
	mtFY03   = "AAM-FY-03"
	mtClk03  = "AAM-CLK-03"
)

type mtClock int

const (
	mtClockOK mtClock = iota
	mtClockSkewed
	mtClockOffline
)

// mtNotifier records the notification calls maintenance makes.
type mtNotifier struct {
	raised    []notify.Event
	keyCloses []mtKeyClose
	forCloses []mtForClose
}

type mtKeyClose struct{ key, reason string }

type mtForClose struct {
	target, fyName, reason string
	classes                []string
}

var _ MaintNotifier = (*mtNotifier)(nil)

func (n *mtNotifier) Raise(_ context.Context, ev notify.Event) error {
	n.raised = append(n.raised, ev)
	return nil
}

func (n *mtNotifier) CloseKey(_ context.Context, key, reason string) error {
	n.keyCloses = append(n.keyCloses, mtKeyClose{key, reason})
	return nil
}

func (n *mtNotifier) CloseFor(_ context.Context, target, fyName string, classes []string, reason string) ([]string, error) {
	n.forCloses = append(n.forCloses, mtForClose{target, fyName, reason, classes})
	return nil, nil
}

// mtSource adapts the real source.CreateFYFolder to MaintSourceFS.
type mtSource struct{}

var _ MaintSourceFS = mtSource{}

func (mtSource) CreateFYFolder(parent string, f fy.FY, now time.Time) (source.CreateResult, error) {
	return source.CreateFYFolder(parent, f, now)
}

// mtRig is one maintenance job on a temporary AAM environment with a fake clock.
type mtRig struct {
	t   *testing.T
	env *tempenv.Env
	cfg config.Config
	src string
	ntf *mtNotifier
	job *Job
}

// mtAt is a wall time in IST, the zone every FY rule uses.
func mtAt(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, buildinfo.IST())
}

// mtChecker returns the clock checker. OK and SKEWED answer from a local server whose Date header is
// the fake clock (shifted by two hours when SKEWED); OFFLINE points at a closed port.
func mtChecker(t *testing.T, env *tempenv.Env, clock mtClock) *clockcheck.Checker {
	t.Helper()
	if clock == mtClockOffline {
		return &clockcheck.Checker{URL: "http://127.0.0.1:1/", URLFallback: "http://127.0.0.1:1/"}
	}
	skew := time.Duration(0)
	if clock == mtClockSkewed {
		skew = 2 * time.Hour
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", env.Clock.Now().Add(skew).UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return &clockcheck.Checker{Client: srv.Client(), URL: srv.URL, URLFallback: srv.URL}
}

func mtNewRig(t *testing.T, start time.Time, clock mtClock) *mtRig {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: start})
	cfg := config.Default()
	cfg.Source.Mode = "fy"
	cfg.Source.Path = t.TempDir()
	r := &mtRig{t: t, env: env, cfg: cfg, src: cfg.Source.Path, ntf: &mtNotifier{}}
	r.job = New(Deps{
		Store:    env.DB,
		Notify:   r.ntf,
		Clock:    mtChecker(t, env, clock),
		Source:   mtSource{},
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
func (r *mtRig) run(at time.Time) Result {
	r.t.Helper()
	r.env.Clock.Set(at)
	return r.job.Run(context.Background(), store.Run{Job: "maintenance", ScheduledFor: at})
}

func (r *mtRig) setSetting(key, value string) {
	r.t.Helper()
	if err := r.env.DB.SetSetting(context.Background(), key, value); err != nil {
		r.t.Fatalf("set %s: %v", key, err)
	}
}

func (r *mtRig) setTime(key string, at time.Time) {
	r.t.Helper()
	ctx := context.Background()
	if err := r.env.DB.Write(ctx, func(tx *store.Tx) error { return tx.SetTime(ctx, key, at) }); err != nil {
		r.t.Fatalf("set time %s: %v", key, err)
	}
}

func (r *mtRig) setting(key string) (string, bool) {
	r.t.Helper()
	v, ok, err := r.env.DB.GetSetting(context.Background(), key)
	if err != nil {
		r.t.Fatalf("get %s: %v", key, err)
	}
	return v, ok
}

// seedInstalled puts installed_at well before the FY26-27 start, so FY25-26 is not install-floor retired.
func (r *mtRig) seedInstalled() {
	r.t.Helper()
	r.setTime(store.KeyInstalledAt, mtAt(2024, 6, 1, 9, 0))
}

// seedPrev writes a stored previous-FY state for target (fy_state, fy_active_since, final_deadline).
func (r *mtRig) seedPrev(target, state string) {
	r.t.Helper()
	r.setSetting(store.KeyFYState(target, mtPrevFY), state)
	r.setTime(store.KeyFYActiveSince(target, mtPrevFY), mtAt(2026, 4, 1, 0, 0))
	r.setSetting(store.KeyFinalDeadline(target, mtPrevFY), "2026-04-30")
}

// goodRun inserts a SUCCESS backup row of target for fyName that started at started (07 s6.15 step 5).
func (r *mtRig) goodRun(target, fyName string, started time.Time) {
	r.t.Helper()
	r.runWith(target, fyName, started, "SUCCESS")
}

// mtCleanFinal is the detail of a real final pass of the old year: it always carries the full comparison (P84).
const mtCleanFinal = `{"full_check":{"ran":true,"result":"verified"}}`

// runWith inserts a finished backup row of target for fyName with status st that started at started. A SUCCESS
// row carries a clean full comparison, as the runner's final pass of the old year writes it (P84).
func (r *mtRig) runWith(target, fyName string, started time.Time, st string) {
	r.t.Helper()
	detail := ""
	if st == "SUCCESS" {
		detail = mtCleanFinal
	}
	r.runDetail(target, fyName, started, st, "", detail)
}

// runDetail is runWith with the row's status_reason and detail JSON given.
func (r *mtRig) runDetail(target, fyName string, started time.Time, st, reason, detail string) {
	r.t.Helper()
	ctx := context.Background()
	if err := r.env.DB.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: target, FY: fyName, PassOrder: 1, Trigger: "scheduled",
			Status: "QUEUED", ScheduledFor: started, AppVersion: "test",
		})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: started, BootID: "boot", PID: 1}); err != nil {
			return err
		}
		return tx.Finish(ctx, id, store.Terminal{Status: st, StatusReason: reason, EndedAt: started.Add(time.Hour), DetailPatch: detail})
	}); err != nil {
		r.t.Fatalf("insert %s run: %v", st, err)
	}
}

// raisedFY01 returns the AAM-FY-01 events raised so far.
func (r *mtRig) raisedFY01() []notify.Event {
	var out []notify.Event
	for _, ev := range r.ntf.raised {
		if ev.Code == mtFY01 {
			out = append(out, ev)
		}
	}
	return out
}

// closedKey reports whether CloseKey was called with key.
func (r *mtRig) closedKey(key string) bool {
	for _, c := range r.ntf.keyCloses {
		if c.key == key {
			return true
		}
	}
	return false
}

// closedFinal reports whether CloseFor closed class final of (target, fyName).
func (r *mtRig) closedFinal(target, fyName string) bool {
	for _, c := range r.ntf.forCloses {
		if c.target != target || c.fyName != fyName {
			continue
		}
		for _, cl := range c.classes {
			if cl == "final" {
				return true
			}
		}
	}
	return false
}

// mtFolders lists the sub-folder names of dir in sorted order (ReadDir sorts by name).
func mtFolders(t *testing.T, dir string) []string {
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

func mtWantStatus(t *testing.T, when string, res Result, status string) {
	t.Helper()
	if res.Status != status || (status == "SUCCESS" && res.Fault != "") {
		t.Fatalf("%s: status %q fault %q, want %s", when, res.Status, res.Fault, status)
	}
}

// RUN-308: on the activation day (1 Jan by default, P181; 05 s6.3) the next FY folder is created with the
// current one, and AAM-FY-03 is closed (condition gone). On 31 Dec only the current folder exists.
func TestRUN308_FolderCreationActivationDay(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 12, 31, 6, 0), mtClockOK)
	r.seedInstalled()

	res := r.run(mtAt(2026, 12, 31, 6, 0))
	mtWantStatus(t, "Dec 31", res, "SUCCESS")
	if got := mtFolders(t, r.src); !reflect.DeepEqual(got, []string{"FY26-27"}) {
		t.Errorf("Dec 31 folders = %v, want [FY26-27] (next FY not active before 1 Jan, P181)", got)
	}

	res = r.run(mtAt(2027, 1, 1, 6, 0))
	mtWantStatus(t, "Jan 1", res, "SUCCESS")
	if got := mtFolders(t, r.src); !reflect.DeepEqual(got, []string{"FY26-27", "FY27-28"}) {
		t.Errorf("Jan 1 folders = %v, want [FY26-27 FY27-28]", got)
	}
	if _, err := os.Stat(filepath.Join(r.src, "FY27-28", "README_FY.txt")); err != nil {
		t.Errorf("README_FY.txt not written into FY27-28: %v", err)
	}
	if !r.closedKey("system:-:-:" + mtFY03) {
		t.Errorf("CloseKey for system:-:-:%s not called after folders were created", mtFY03)
	}
}

// RUN-309: the source parent is missing, so the folder step fails with AAM-FY-03. The parent is never
// created and AAM-FY-03 is not closed.
func TestRUN309_FolderCreationFailsParentMissing(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 6, 15, 6, 0), mtClockOK)
	r.seedInstalled()
	missing := filepath.Join(r.src, "gone")
	r.cfg.Source.Path = missing

	res := r.run(mtAt(2026, 6, 15, 6, 0))
	if res.Status != "FAILED" || res.Fault != mtFY03 {
		t.Fatalf("status %q fault %q, want FAILED %s", res.Status, res.Fault, mtFY03)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("source parent was created or unreadable (%v); the parent is never created (09 s6.9)", err)
	}
	if r.closedKey("system:-:-:" + mtFY03) {
		t.Errorf("CloseKey for %s called although the folder step failed", mtFY03)
	}
}

// RUN-311: on the deadline day (2026-04-30, default old_year_deadline) nothing is held; the day after,
// FY25-26 is held and AAM-FY-01 is raised once for (cloud, FY25-26).
func TestRUN311_DeadlineDayBoundary(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 4, 30, 6, 0), mtClockOK)
	r.seedInstalled()

	res := r.run(mtAt(2026, 4, 30, 6, 0))
	mtWantStatus(t, "deadline day", res, "SUCCESS")
	if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st != "active" {
		t.Errorf("deadline day: fy_state = %q, want active", st)
	}
	if n := len(r.raisedFY01()); n != 0 {
		t.Errorf("deadline day: %d AAM-FY-01 raised, want 0", n)
	}

	res = r.run(mtAt(2026, 5, 1, 6, 0))
	mtWantStatus(t, "deadline+1", res, "SUCCESS")
	if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st != "held" {
		t.Errorf("deadline+1: fy_state = %q, want held", st)
	}
	evs := r.raisedFY01()
	if len(evs) != 1 || evs[0].Target != mtTarget || evs[0].FY != mtPrevFY {
		t.Errorf("deadline+1: AAM-FY-01 events = %+v, want exactly one for (%s, %s)", evs, mtTarget, mtPrevFY)
	}
}

// RUN-312: an active FY with a good backup that started on or after active_since is repaired to
// retired on the deadline day after; no AAM-FY-01 is raised and class final is closed.
func TestRUN312_QualifyingGoodRunRepairsRetired(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 5, 1, 6, 0), mtClockOK)
	r.seedInstalled()
	r.seedPrev(mtTarget, "active")
	r.goodRun(mtTarget, mtPrevFY, mtAt(2026, 4, 10, 22, 0))

	res := r.run(mtAt(2026, 5, 1, 6, 0))
	mtWantStatus(t, "deadline+1 with good run", res, "SUCCESS")
	if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st != "retired" {
		t.Errorf("fy_state = %q, want retired", st)
	}
	if _, ok := r.setting(store.KeyFYRetiredAt(mtTarget, mtPrevFY)); !ok {
		t.Errorf("fy_retired_at not written by the repair")
	}
	if n := len(r.raisedFY01()); n != 0 {
		t.Errorf("%d AAM-FY-01 raised, want 0 when a qualifying good run exists", n)
	}
	if !r.closedFinal(mtTarget, mtPrevFY) {
		t.Errorf("class final not closed for (%s, %s) by the repair", mtTarget, mtPrevFY)
	}
}

// RUN-312 sub-case: a good run that started before active_since does not qualify (05 s6.6, E-07), so
// the FY is held and AAM-FY-01 is raised.
func TestRUN312_GoodRunBeforeActiveSinceDoesNotQualify(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 5, 1, 6, 0), mtClockOK)
	r.seedInstalled()
	r.seedPrev(mtTarget, "active")
	r.goodRun(mtTarget, mtPrevFY, mtAt(2026, 3, 20, 22, 0))

	res := r.run(mtAt(2026, 5, 1, 6, 0))
	mtWantStatus(t, "deadline+1 old good run", res, "SUCCESS")
	if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st != "held" {
		t.Errorf("fy_state = %q, want held (run started before active_since)", st)
	}
	if n := len(r.raisedFY01()); n != 1 {
		t.Errorf("%d AAM-FY-01 raised, want 1", n)
	}
}

// RUN-312 sub-case (R5): a SKIPPED_FILES run is good but never final, so it does not retire the FY at
// the deadline, and a newer SKIPPED_FILES run does not hide an older qualifying SUCCESS run.
func TestRUN312_SkippedFilesDoesNotQualify(t *testing.T) {
	t.Run("only_skipped_files", func(t *testing.T) {
		r := mtNewRig(t, mtAt(2026, 5, 1, 6, 0), mtClockOK)
		r.seedInstalled()
		r.seedPrev(mtTarget, "active")
		r.runWith(mtTarget, mtPrevFY, mtAt(2026, 4, 10, 22, 0), "SKIPPED_FILES")

		res := r.run(mtAt(2026, 5, 1, 6, 0))
		mtWantStatus(t, "deadline+1 skipped files run", res, "SUCCESS")
		if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st != "held" {
			t.Errorf("fy_state = %q, want held (a SKIPPED_FILES run is not final)", st)
		}
		if n := len(r.raisedFY01()); n != 1 {
			t.Errorf("%d AAM-FY-01 raised, want 1", n)
		}
	})
	t.Run("success_then_skipped_files", func(t *testing.T) {
		r := mtNewRig(t, mtAt(2026, 5, 1, 6, 0), mtClockOK)
		r.seedInstalled()
		r.seedPrev(mtTarget, "active")
		r.runWith(mtTarget, mtPrevFY, mtAt(2026, 4, 10, 22, 0), "SUCCESS")
		r.runWith(mtTarget, mtPrevFY, mtAt(2026, 4, 20, 22, 0), "SKIPPED_FILES")

		res := r.run(mtAt(2026, 5, 1, 6, 0))
		mtWantStatus(t, "deadline+1 success then skipped", res, "SUCCESS")
		if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st != "retired" {
			t.Errorf("fy_state = %q, want retired (the older SUCCESS run qualifies)", st)
		}
	})
}

// RUN-313: a held FY stays held on later days and raises AAM-FY-01 only once.
func TestRUN313_HeldStaysWithoutSecondRaise(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 5, 5, 6, 0), mtClockOK)
	r.seedInstalled()
	r.seedPrev(mtTarget, "held")

	for _, d := range []time.Time{mtAt(2026, 5, 5, 6, 0), mtAt(2026, 5, 6, 6, 0)} {
		res := r.run(d)
		mtWantStatus(t, d.Format("2006-01-02"), res, "SUCCESS")
	}
	if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st != "held" {
		t.Errorf("fy_state = %q, want held", st)
	}
	if n := len(r.raisedFY01()); n != 0 {
		t.Errorf("%d AAM-FY-01 raised for an already held FY, want 0", n)
	}
}

// RUN-314: raising AAM-FY-01 does not fail maintenance.
func TestRUN314_FY01DoesNotFailMaintenance(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 5, 1, 6, 0), mtClockOK)
	r.seedInstalled()
	r.seedPrev(mtTarget, "active")

	res := r.run(mtAt(2026, 5, 1, 6, 0))
	if res.Status != "SUCCESS" || res.Fault != "" {
		t.Errorf("status %q fault %q, want SUCCESS with no fault", res.Status, res.Fault)
	}
	if n := len(r.raisedFY01()); n != 1 {
		t.Errorf("%d AAM-FY-01 raised, want 1 (the raise must still happen)", n)
	}
}

// RUN-315: the deadline is evaluated per target. The retired cloud FY is left alone and only the
// NAS target, active past its deadline, is held and raised.
func TestRUN315_DeadlinePerTarget(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 5, 1, 6, 0), mtClockOK)
	r.cfg.NAS = &config.NAS{Path: "nas-share"}
	r.seedInstalled()
	r.setSetting(store.KeyFYState(mtTarget, mtPrevFY), "retired")
	r.setTime(store.KeyFYRetiredAt(mtTarget, mtPrevFY), mtAt(2026, 4, 20, 6, 0))

	res := r.run(mtAt(2026, 5, 1, 6, 0))
	mtWantStatus(t, "deadline+1 two targets", res, "SUCCESS")
	evs := r.raisedFY01()
	if len(evs) != 1 || evs[0].Target != "nas" || evs[0].FY != mtPrevFY {
		t.Errorf("AAM-FY-01 events = %+v, want exactly one for (nas, %s)", evs, mtPrevFY)
	}
	if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st != "retired" {
		t.Errorf("cloud fy_state = %q, want retired (unchanged)", st)
	}
	if st, _ := r.setting(store.KeyFYState("nas", mtPrevFY)); st != "held" {
		t.Errorf("nas fy_state = %q, want held", st)
	}
}

// RUN-316: LoadPrevFY on first use returns the active state with the exact three settings, and it
// writes nothing (the caller writes Init in its own transaction, 07 s6.15.6).
func TestRUN316_LoadPrevFYFirstUse(t *testing.T) {
	now := mtAt(2026, 6, 15, 6, 0)
	r := mtNewRig(t, now, mtClockOK)
	r.seedInstalled()

	e, err := LoadPrevFY(context.Background(), r.env.DB, mtTarget, now, &r.cfg)
	if err != nil {
		t.Fatalf("LoadPrevFY: %v", err)
	}
	if e.FY.Name() != mtPrevFY || e.State != fy.StateActive {
		t.Fatalf("FY %q state %q, want %s active", e.FY.Name(), e.State, mtPrevFY)
	}
	want := map[string]string{
		store.KeyFYState(mtTarget, mtPrevFY):       "active",
		store.KeyFYActiveSince(mtTarget, mtPrevFY): mtAt(2026, 4, 1, 0, 0).Format(time.RFC3339),
		store.KeyFinalDeadline(mtTarget, mtPrevFY): "2026-04-30",
	}
	got := map[string]string{}
	for _, s := range e.Init {
		got[s.Key] = s.Value
	}
	if !reflect.DeepEqual(got, want) || len(e.Init) != len(want) {
		t.Errorf("Init = %v, want exactly %v", e.Init, want)
	}
	if _, ok := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); ok {
		t.Errorf("LoadPrevFY wrote fy_state; it must be pure")
	}
}

// mtCalendar runs the daily maintenance (06:00 IST) over calendar 2025..2027 with installed_at in
// 2024 and returns the AAM-FY-01 count per "target|FY" (non-zero entries only). withGood inserts a
// good backup of cloud FY25-26 that started on 2026-04-10, before the 2026-04-30 deadline.
func mtCalendar(t *testing.T, withGood bool) map[string]int {
	t.Helper()
	r := mtNewRig(t, mtAt(2025, 1, 1, 6, 0), mtClockOK)
	r.seedInstalled()
	if withGood {
		r.goodRun(mtTarget, mtPrevFY, mtAt(2026, 4, 10, 22, 0))
	}
	for d := mtAt(2025, 1, 1, 6, 0); d.Before(mtAt(2028, 1, 1, 0, 0)); d = d.AddDate(0, 0, 1) {
		res := r.run(d)
		if res.Status != "SUCCESS" {
			t.Fatalf("%s: status %q fault %q, want SUCCESS", d.Format("2006-01-02"), res.Status, res.Fault)
		}
	}
	counts := map[string]int{}
	for _, ev := range r.raisedFY01() {
		counts[ev.Target+"|"+ev.FY]++
	}
	return counts
}

// RUN-317: over three calendar years exactly one AAM-FY-01 per (target, FY) with no good run, and none
// when a good run exists by the deadline. FY24-25, FY25-26 and FY26-27 have deadlines in the window.
func TestRUN317_CalendarOneRaisePerFYWithoutGoodRun(t *testing.T) {
	got := mtCalendar(t, false)
	want := map[string]int{"cloud|FY24-25": 1, "cloud|FY25-26": 1, "cloud|FY26-27": 1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("AAM-FY-01 counts = %v, want %v", got, want)
	}
}

func TestRUN317_CalendarNoRaiseWhenGoodRunByDeadline(t *testing.T) {
	got := mtCalendar(t, true)
	want := map[string]int{"cloud|FY24-25": 1, "cloud|FY26-27": 1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("AAM-FY-01 counts = %v, want %v (no raise for FY25-26 with a good run by the deadline)", got, want)
	}
}

// RUN-318: extend_final (07 s6.18, 05 s6.8) after the first raise moves the deadline to today+7. The
// deadline day itself raises nothing; the day after the new deadline raises a second time.
func TestRUN318_ExtendThenSecondExpiry(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 4, 30, 6, 0), mtClockOK)
	r.seedInstalled()
	r.run(mtAt(2026, 4, 30, 6, 0))
	r.run(mtAt(2026, 5, 1, 6, 0))
	if n := len(r.raisedFY01()); n != 1 {
		t.Fatalf("first expiry: %d AAM-FY-01 raised, want 1", n)
	}

	ctx := context.Background()
	extendAt := mtAt(2026, 5, 1, 9, 0)
	r.env.Clock.Set(extendAt)
	if err := r.env.DB.Write(ctx, func(tx *store.Tx) error {
		e, err := LoadPrevFY(ctx, tx, mtTarget, extendAt, &r.cfg)
		if err != nil {
			return err
		}
		_, ch, err := fy.OnExtend(e, mtTarget, extendAt)
		if err != nil {
			return err
		}
		for _, w := range ch.Writes {
			if err := tx.SetSetting(ctx, w.Key, w.Value); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("extend_final: %v", err)
	}
	if st, _ := r.setting(store.KeyFinalDeadline(mtTarget, mtPrevFY)); st != "2026-05-08" {
		t.Errorf("final_deadline after extend = %q, want 2026-05-08", st)
	}
	if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st != "active" {
		t.Errorf("fy_state after extend = %q, want active", st)
	}

	res := r.run(mtAt(2026, 5, 8, 6, 0))
	mtWantStatus(t, "new deadline day", res, "SUCCESS")
	if n := len(r.raisedFY01()); n != 1 {
		t.Errorf("new deadline day: %d AAM-FY-01 raised, want still 1", n)
	}

	res = r.run(mtAt(2026, 5, 9, 6, 0))
	mtWantStatus(t, "new deadline+1", res, "SUCCESS")
	evs := r.raisedFY01()
	if len(evs) != 2 || evs[1].Target != mtTarget || evs[1].FY != mtPrevFY {
		t.Errorf("second expiry: AAM-FY-01 events = %+v, want a second raise for (%s, %s)", evs, mtTarget, mtPrevFY)
	}
}

// Clock gate (07 s6.15 step 4): a SKEWED clock skips FY folder creation and fails maintenance with
// AAM-CLK-03.
func TestRUN308_SkewedClockCreatesNoFolders(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 12, 31, 6, 0), mtClockSkewed)
	r.seedInstalled()

	res := r.run(mtAt(2026, 12, 31, 6, 0))
	if res.Clock.Kind != clockcheck.KindSkewed {
		t.Fatalf("clock kind %q, want SKEWED", res.Clock.Kind)
	}
	if res.Status != "FAILED" || res.Fault != mtClk03 {
		t.Errorf("status %q fault %q, want FAILED %s", res.Status, res.Fault, mtClk03)
	}
	if got := mtFolders(t, r.src); len(got) != 0 {
		t.Errorf("folders %v created on a SKEWED clock, want none (fyOK gate)", got)
	}
}

// Clock gate (07 s6.15 step 5): a SKEWED clock on the day after the deadline holds nothing and raises
// nothing; maintenance is FAILED with AAM-CLK-03.
func TestRUN311_SkewedClockNoDeadlineHold(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 5, 1, 6, 0), mtClockSkewed)
	r.seedInstalled()
	r.seedPrev(mtTarget, "active")

	res := r.run(mtAt(2026, 5, 1, 6, 0))
	if res.Status != "FAILED" || res.Fault != mtClk03 {
		t.Errorf("status %q fault %q, want FAILED %s", res.Status, res.Fault, mtClk03)
	}
	if n := len(r.raisedFY01()); n != 0 {
		t.Errorf("%d AAM-FY-01 raised on a SKEWED clock, want 0 (deadlineOK gate)", n)
	}
	if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st != "active" {
		t.Errorf("fy_state = %q, want active (deadline step skipped)", st)
	}
}

// RUN-303b (M4 in spec 07 s10): an UNVERIFIED clock that is not plausible (offline, no run history)
// still creates the FY folders (fyOK), skips the deadline step (no hold, no AAM-FY-01), and SUCCEEDS.
func TestRUN303b_UnverifiedNotPlausibleCreatesFoldersNoDeadline(t *testing.T) {
	r := mtNewRig(t, mtAt(2026, 5, 1, 6, 0), mtClockOffline)
	r.seedInstalled()

	res := r.run(mtAt(2026, 5, 1, 6, 0))
	if res.Clock.Kind != clockcheck.KindUnverified || res.Clock.Plausible {
		t.Fatalf("clock kind %q plausible %v, want UNVERIFIED and not plausible", res.Clock.Kind, res.Clock.Plausible)
	}
	mtWantStatus(t, "unverified not plausible", res, "SUCCESS")
	if got := mtFolders(t, r.src); !reflect.DeepEqual(got, []string{"FY26-27"}) {
		t.Errorf("folders = %v, want [FY26-27] (fyOK allows folder creation)", got)
	}
	if n := len(r.raisedFY01()); n != 0 {
		t.Errorf("%d AAM-FY-01 raised, want 0 (deadlineOK false)", n)
	}
	if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st == "held" {
		t.Errorf("fy_state = held, want no deadline decision")
	}
}

// P84, P186: at the deadline (06:00 on 1 May) a SUCCESS pass qualifies only with a clean full comparison of the
// year. A comparison that was cut off, could not check, or never ran (a quick check only, or an empty year that
// was nothing_to_do, P185) leaves the year held with AAM-FY-01, never retired.
func TestP186_DeadlineNeedsCleanFinalCompare(t *testing.T) {
	cases := []struct {
		name, reason, detail, want string
	}{
		{"clean comparison", "", mtCleanFinal, "retired"},
		{"repaired then clean", "", `{"full_check":{"ran":true,"result":"repaired","repaired_paths":1}}`, "retired"},
		{"cut off by the window", "", `{"full_check":{"ran":true,"result":"incomplete"}}`, "held"},
		{"could not check", "", `{"full_check":{"ran":true,"result":"could_not_check"}}`, "held"},
		{"quick check only", "", `{"verify":{"Pass":true}}`, "held"},
		{"empty year", "nothing_to_do", `{"nothing_to_do":true}`, "held"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := mtNewRig(t, mtAt(2026, 5, 1, 6, 0), mtClockOK)
			r.seedInstalled()
			r.seedPrev(mtTarget, "active")
			r.runDetail(mtTarget, mtPrevFY, mtAt(2026, 4, 30, 22, 0), "SUCCESS", c.reason, c.detail)

			res := r.run(mtAt(2026, 5, 1, 6, 0))
			mtWantStatus(t, c.name, res, "SUCCESS")
			if st, _ := r.setting(store.KeyFYState(mtTarget, mtPrevFY)); st != c.want {
				t.Fatalf("fy_state = %q, want %s", st, c.want)
			}
			wantRaise := 0
			if c.want == "held" {
				wantRaise = 1
			}
			if n := len(r.raisedFY01()); n != wantRaise {
				t.Errorf("%d AAM-FY-01 raised, want %d", n, wantRaise)
			}
		})
	}
}
