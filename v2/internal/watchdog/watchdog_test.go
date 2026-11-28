package watchdog_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/sched"
	"aam/internal/notify"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
	"aam/internal/watchdog"
	"aam/internal/winsys"
)

type fakeWin struct {
	info    winsys.ServiceInfo
	starts  int
	killed  []uint32
	elCalls []int
}

func (f *fakeWin) QueryService(string) (winsys.ServiceInfo, error) { return f.info, nil }
func (f *fakeWin) StartService(string) error                       { f.starts++; return nil }
func (f *fakeWin) TerminateProcess(pid uint32) error               { f.killed = append(f.killed, pid); return nil }
func (f *fakeWin) EventLog(id int, _, _ string) error              { f.elCalls = append(f.elCalls, id); return nil }

type fakeNotifier struct {
	raised []string
	closed []string
}

func (f *fakeNotifier) Raise(_ context.Context, e notify.Event) error {
	f.raised = append(f.raised, e.Code)
	return nil
}
func (f *fakeNotifier) CloseKey(_ context.Context, key, _ string) error {
	f.closed = append(f.closed, key)
	return nil
}

type fakeFallback struct {
	sent []string
}

func (f *fakeFallback) Send(_ context.Context, code string, _ time.Time) error {
	f.sent = append(f.sent, code)
	return nil
}

func TestWDG_Rules0to4(t *testing.T) {
	ist := buildinfo.IST()
	now := time.Date(2026, 11, 28, 22, 0, 0, 0, ist)
	env := tempenv.New(t, tempenv.Options{Now: now})
	cfg := config.Default()

	// Rule 0: fresh maintenance.flag skips everything (no state file written)
	flagBytes, _ := json.Marshal(map[string]string{"created_at": buildinfo.TS(now.Add(-5 * time.Minute))})
	_ = os.WriteFile(env.Paths.MaintenanceFlag(), flagBytes, 0o600)
	fw := &fakeWin{info: winsys.ServiceInfo{State: winsys.StateStopped, StartType: "automatic"}}
	watchdog.Run(context.Background(), watchdog.Deps{
		Paths:      env.Paths,
		Now:        env.Clock.Now,
		Win:        fw,
		LoadConfig: func(string) (*config.Config, error) { return &cfg, nil },
		OpenDB:     func(context.Context) (*store.DB, error) { return env.DB, nil },
	})
	if fw.starts != 0 {
		t.Fatalf("expected 0 starts under maintenance.flag, got %d", fw.starts)
	}
	if _, err := os.Stat(env.Paths.WatchdogState()); !os.IsNotExist(err) {
		t.Fatalf("expected no state file written during maintenance.flag")
	}
	_ = os.Remove(env.Paths.MaintenanceFlag())

	// Rule 1: STOPPED + automatic -> StartService
	ntf := &fakeNotifier{}
	watchdog.Run(context.Background(), watchdog.Deps{
		Paths:      env.Paths,
		Now:        env.Clock.Now,
		Win:        fw,
		Notify:     ntf,
		LoadConfig: func(string) (*config.Config, error) { return &cfg, nil },
		OpenDB:     func(context.Context) (*store.DB, error) { return env.DB, nil },
	})
	if fw.starts != 1 {
		t.Fatalf("expected 1 service start, got %d", fw.starts)
	}

	// Rule 2: RUNNING + stale heartbeat -> TerminateProcess + AAM-SVC-04
	_ = sched.WriteHeartbeat(env.Paths, now.Add(-45*time.Minute), 999, "b1")
	fw2 := &fakeWin{info: winsys.ServiceInfo{State: winsys.StateRunning, Pid: 999}}
	ntf2 := &fakeNotifier{}
	watchdog.Run(context.Background(), watchdog.Deps{
		Paths:      env.Paths,
		Now:        env.Clock.Now,
		Win:        fw2,
		Notify:     ntf2,
		LoadConfig: func(string) (*config.Config, error) { return &cfg, nil },
		OpenDB:     func(context.Context) (*store.DB, error) { return env.DB, nil },
	})
	if len(fw2.killed) != 1 || fw2.killed[0] != 999 || len(ntf2.raised) == 0 || ntf2.raised[0] != faults.CodeSVC04 {
		t.Fatalf("stale heartbeat: killed=%v raised=%v", fw2.killed, ntf2.raised)
	}

	// Rule 4: config invalid -> fallback AAM-SYS-12 with cooldown
	fb := &fakeFallback{}
	watchdog.Run(context.Background(), watchdog.Deps{
		Paths:      env.Paths,
		Now:        env.Clock.Now,
		Win:        &fakeWin{info: winsys.ServiceInfo{State: winsys.StateNotInstalled}},
		Fallback:   fb,
		LoadConfig: func(string) (*config.Config, error) { return nil, errors.New("bad toml") },
	})
	// Second run within 24h -> suppressed by cooldown
	watchdog.Run(context.Background(), watchdog.Deps{
		Paths:      env.Paths,
		Now:        env.Clock.Now,
		Win:        &fakeWin{info: winsys.ServiceInfo{State: winsys.StateNotInstalled}},
		Fallback:   fb,
		LoadConfig: func(string) (*config.Config, error) { return nil, errors.New("bad toml") },
	})
	if len(fb.sent) != 1 || fb.sent[0] != faults.CodeSYS12 {
		t.Fatalf("fallback sent = %v, want [AAM-SYS-12]", fb.sent)
	}

	// Overdue pure check
	od, _ := watchdog.Overdue(watchdog.OverdueTarget{
		Name:        "cloud",
		LastGood:    now.Add(-40 * time.Hour),
		Period:      24 * time.Hour,
		MaxHours:    6 * time.Hour,
		OpenIncident: false,
	}, now, 4*time.Hour)
	if !od {
		t.Fatal("expected overdue at 40h > 24+6+4h")
	}
}
