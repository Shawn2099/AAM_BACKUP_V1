package runner_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/notify"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

// M4-C16b-T (spec 07 s6.5 step 1 clock gate, spec 27 s3 Result.AllowsFYActions, D-076, D-077, D-082).
//
// The runner prepare phase calls the clock checker with purpose ForFY in fy mode. A SKEWED clock
// fails the pass with AAM-CLK-03 at prepare. A forward-suspect clock continues the pass with
// fyActionsAllowed=false: MayCreate is false (no FY folder is created, guard Decide then fails the
// missing source folder with AAM-SRC-01) and no previous-FY good run retires the FY.
//
// The runner does not have the clock gate yet (no Deps.Clock field, D-082). The tests inject the
// checker through a Deps field named Clock of type *clockcheck.Checker, set with reflection so this
// file compiles either way. A nil checker means no gate (today's behaviour). While the field is
// missing, every case that injects a checker fails with t.Fatalf at setup, never with a compile
// error. The fake clock fixtures of fystate_test.go, budget_test.go and multipass_test.go are reused.

// fcSetClock sets Deps.Clock to clk when the field exists. It returns false when the field is absent.
func fcSetClock(t *testing.T, d *runner.Deps, clk *clockcheck.Checker) bool {
	t.Helper()
	f := reflect.ValueOf(d).Elem().FieldByName("Clock")
	if !f.IsValid() {
		return false
	}
	if !f.CanSet() || f.Type() != reflect.TypeOf(clk) {
		t.Fatalf("runner.Deps.Clock has type %v, want *clockcheck.Checker", f.Type())
	}
	f.Set(reflect.ValueOf(clk))
	return true
}

// fcRunner builds the fy-mode guarded cloud runner of fystate_test.go and injects clk as
// Deps.Clock. A nil clk leaves the gate unset.
func fcRunner(t *testing.T, tool *fsTool, src string, clk *clockcheck.Checker) (*runner.Runner, *tempenv.Env, *fsNotifier) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: bdT0})
	tool.clk = env.Clock
	cfg := config.Default()
	cfg.Source.Mode = "fy"
	cfg.Source.Path = src
	cfg.Guards.MaxDeleteFiles = 100
	cfg.Guards.MaxDeletePercent = 1000
	cfg.Guards.MinDeleteFloorFiles = 100
	ntf := &fsNotifier{ended: map[int64]notify.RunEndInfo{}}
	d := runner.Deps{
		DiskFree:     diskfree.Fake,
		Store:        env.DB,
		Tool:         withLog(tool),
		Targets:      map[string]target.Target{mpTarget: realStubTarget{name: mpTarget}},
		Notify:       ntf,
		Config:       func() *config.Config { return &cfg },
		Paths:        env.Paths,
		Now:          env.Clock.Now,
		BootID:       "b1",
		PID:          1,
		EnableGuards: true,
	}
	if clk != nil && !fcSetClock(t, &d, clk) {
		// Not a setup failure: the scenario still runs, so the assertions show what the runner does
		// without the gate (D-082, M4-C16b).
		t.Logf("runner.Deps has no Clock field: the FY clock gate is not wired, checker not injected")
	}
	r, err := runner.New(d)
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	if err := env.DB.SetSetting(context.Background(), store.KeyAdoptedMarkerID(mpTarget), "m1"); err != nil {
		t.Fatalf("adopt marker: %v", err)
	}
	return r, env, ntf
}

// fcChecker returns a Checker whose only reference is a local server that reports serverDate in
// its Date header. A skew of more than 10 min gives SKEWED; a date at bdT0 gives OK.
func fcChecker(t *testing.T, serverDate time.Time) *clockcheck.Checker {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", serverDate.UTC().Format(http.TimeFormat))
	}))
	t.Cleanup(srv.Close)
	return &clockcheck.Checker{URL: srv.URL}
}

// fcOfflineChecker returns a Checker whose only reference refuses connections, so the check falls
// back to the run history (27 s6.1 step 6).
func fcOfflineChecker(t *testing.T) *clockcheck.Checker {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	return &clockcheck.Checker{URL: url}
}

// fcSeedHistory records one started run at at, the newest run start the offline fallback reads
// (27 s6.1). The row is left RUNNING; the test never executes it.
func fcSeedHistory(t *testing.T, env *tempenv.Env, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{
			Job:          "backup",
			Target:       mpTarget,
			PassOrder:    0,
			Trigger:      "manual",
			ScheduledFor: at,
			Status:       string(status.Queued),
			AppVersion:   "test",
		})
		if err != nil {
			return err
		}
		return tx.MarkRunning(ctx, id, store.RunStart{StartedAt: at, BootID: "old", PID: 1})
	}); err != nil {
		t.Fatalf("seed run history: %v", err)
	}
}

// fcFolderExists reports whether src/name exists on disk.
func fcFolderExists(t *testing.T, src, name string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(src, name))
	if err == nil {
		return true
	}
	if os.IsNotExist(err) {
		return false
	}
	t.Fatalf("stat %s: %v", name, err)
	return false
}

// Case (a): a SKEWED clock pauses the run (phase C, P29: was FAILED AAM-CLK-03), records the SKEWED result in
// clock_last, and creates no FY folder for the current FY. The clock is 2 hours behind internet time: the
// runner's own watcher has no domain role reader, so it applies the domain controller rule (P171), which
// pauses above 1 hour (1 hour exactly only mails).
func TestM4C16bSkewedClockBlocksFYFolderCreation(t *testing.T) {
	cur, prev, _ := bdFYs()
	src := bdSource(t, prev) // the current FY folder is missing
	tool := &fsTool{inner: bdGuardTool()}
	r, env, _ := fcRunner(t, tool, src, fcChecker(t, bdT0.Add(2*time.Hour)))
	mpSeed(t, env, mpStored("active", ""))
	rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: cur, Order: 0})
	bdExec(r, rows[0])

	if fcFolderExists(t, src, cur) {
		t.Errorf("FY folder %s was created on a SKEWED clock, want none (07 s6.5 step 1, MayCreate false)", cur)
	}
	// Phase C (P29, ARCHITECTURE s11): a wrong clock pauses the run; the row waits in the queue.
	row := nasPassRow(t, env, rows[0].ID)
	if row.Status != string(status.Queued) || row.NotBefore == nil {
		t.Errorf("status = %s (fault %s, not_before %v), want QUEUED and paused (P29)",
			row.Status, bdPtr(row.FaultCode), row.NotBefore)
	}
	if v, _ := mpGetSetting(t, env, store.KeyClockLast); !strings.Contains(v, "SKEWED") {
		t.Errorf("clock_last = %q, want the SKEWED result (07 s6.5 step 1)", v)
	}
}

// Case (b): a forward-suspect clock without internet time. P166 (7) replaces phase C's pause (P55): offline with
// nothing wrong the backup runs, with FY actions off (P68). The previous FY is not retired and no missing folder
// is created (the pass then fails the missing source folder, AAM-SRC-01).
func TestM4C16bForwardSuspectBlocksFYActions(t *testing.T) {
	cur, prev, _ := bdFYs()

	t.Run("prev_fy_good_run_does_not_retire", func(t *testing.T) {
		src := bdSource(t, cur, prev)
		tool := &fsTool{inner: bdGuardTool()}
		r, env, ntf := fcRunner(t, tool, src, fcOfflineChecker(t))
		// The newest start is 9 days before now, beyond the 8-day forward limit (27 s6.1).
		fcSeedHistory(t, env, bdT0.Add(-9*24*time.Hour))
		mpSeed(t, env, mpStored("active", ""))
		rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: prev, Order: 1})
		bdExec(r, rows[0])

		row := nasPassRow(t, env, rows[0].ID)
		if row.Status != string(status.Success) {
			t.Fatalf("status = %s (reason %s, fault %s), want SUCCESS: offline, the backup runs (P166 (7))",
				row.Status, bdPtr(row.StatusReason), bdPtr(row.FaultCode))
		}
		_ = ntf
		if v, _ := mpGetSetting(t, env, store.KeyFYState(mpTarget, prev)); !strings.Contains(v, "active") {
			t.Fatalf("fy_state = %q, want still active", v)
		}
	})

	t.Run("cur_fy_folder_not_created", func(t *testing.T) {
		src := bdSource(t, prev) // the current FY folder is missing
		tool := &fsTool{inner: bdGuardTool()}
		r, env, _ := fcRunner(t, tool, src, fcOfflineChecker(t))
		fcSeedHistory(t, env, bdT0.Add(-9*24*time.Hour))
		mpSeed(t, env, mpStored("active", ""))
		rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: cur, Order: 0})
		bdExec(r, rows[0])

		if fcFolderExists(t, src, cur) {
			t.Errorf("FY folder %s was created on a forward-suspect clock, want none (MayCreate false)", cur)
		}
		row := nasPassRow(t, env, rows[0].ID)
		if row.Status != string(status.Failed) || bdPtr(row.FaultCode) != faults.CodeSRC01 {
			t.Errorf("status = %s (fault %s), want FAILED AAM-SRC-01: it ran (P166 (7)) without creating the folder",
				row.Status, bdPtr(row.FaultCode))
		}
	})
}

// Case (c), control: an OK clock allows both the FY folder creation and the previous-FY retirement.
func TestM4C16bOKClockAllowsFYActions(t *testing.T) {
	cur, prev, _ := bdFYs()

	t.Run("cur_fy_folder_created", func(t *testing.T) {
		src := bdSource(t, prev)
		tool := &fsTool{inner: bdGuardTool()}
		r, env, _ := fcRunner(t, tool, src, fcChecker(t, bdT0))
		mpSeed(t, env, mpStored("active", ""))
		rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: cur, Order: 0})
		bdExec(r, rows[0])

		if !fcFolderExists(t, src, cur) {
			t.Errorf("FY folder %s not created on an OK clock, want created (MayCreate true)", cur)
		}
		row := nasPassRow(t, env, rows[0].ID)
		if bdPtr(row.FaultCode) == faults.CodeCLK03 {
			t.Errorf("OK clock failed the pass with AAM-CLK-03")
		}
	})

	t.Run("prev_fy_good_run_retires", func(t *testing.T) {
		src := bdSource(t, cur, prev)
		tool := &fsTool{inner: bdGuardTool()}
		r, env, ntf := fcRunner(t, tool, src, fcChecker(t, bdT0))
		mpSeed(t, env, mpStored("active", ""))
		rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: prev, Order: 1})
		bdExec(r, rows[0])

		row := nasPassRow(t, env, rows[0].ID)
		if row.Status != string(status.Success) {
			t.Fatalf("precondition: status = %s (fault %s), want SUCCESS", row.Status, bdPtr(row.FaultCode))
		}
		fsWantRetired(t, env, ntf, rows[0].ID)
	})
}

// Case (d), control: with no clock checker configured the runner behaves as today, so the FY folder
// is created and the previous FY is retired. The existing RUN-162 and RUN-163 tests rely on this.
func TestM4C16bNoClockCheckerKeepsFYActions(t *testing.T) {
	cur, prev, _ := bdFYs()

	t.Run("cur_fy_folder_created", func(t *testing.T) {
		src := bdSource(t, prev)
		tool := &fsTool{inner: bdGuardTool()}
		r, env, _ := fcRunner(t, tool, src, nil)
		mpSeed(t, env, mpStored("active", ""))
		rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: cur, Order: 0})
		bdExec(r, rows[0])

		if !fcFolderExists(t, src, cur) {
			t.Errorf("FY folder %s not created with no clock checker, want created (today's behaviour)", cur)
		}
	})

	t.Run("prev_fy_good_run_retires", func(t *testing.T) {
		src := bdSource(t, cur, prev)
		tool := &fsTool{inner: bdGuardTool()}
		r, env, ntf := fcRunner(t, tool, src, nil)
		mpSeed(t, env, mpStored("active", ""))
		rows := bdWrite(t, r, env, bdT0.Add(2*time.Hour), runner.PassSpec{FY: prev, Order: 1})
		bdExec(r, rows[0])

		row := nasPassRow(t, env, rows[0].ID)
		if row.Status != string(status.Success) {
			t.Fatalf("precondition: status = %s (fault %s), want SUCCESS", row.Status, bdPtr(row.FaultCode))
		}
		fsWantRetired(t, env, ntf, rows[0].ID)
	})
}
