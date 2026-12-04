package setup_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/setup"
	"aam/internal/winsys"
)

// staleWin adds old services and tasks, by name, to fakeWin (P211).
type staleWin struct {
	*fakeWin
	svcs     map[string]winsys.State
	cfgs     map[string]winsys.ServiceConfig
	tasks    map[string]winsys.TaskInfo
	stopErr  error
	delErr   error
	userErr  error
	stopped  []string
	removed  []string
	delTasks []string
}

func newStaleWin() *staleWin {
	return &staleWin{
		fakeWin: &fakeWin{elevated: true, users: map[string]bool{}, svcState: winsys.StateStopped},
		svcs:    map[string]winsys.State{}, cfgs: map[string]winsys.ServiceConfig{}, tasks: map[string]winsys.TaskInfo{},
	}
}

// addOld adds a service that is AAM Backup's (display name and nssm path as on the trial box).
func (w *staleWin) addOld(name string, st winsys.State) {
	w.svcs[name] = st
	w.cfgs[name] = winsys.ServiceConfig{
		DisplayName: "AAM Backup " + name, BinaryPath: `C:\AAMBackup\deploy\bin\nssm.exe`, Account: "LocalSystem",
	}
}

func (w *staleWin) QueryService(n string) (winsys.ServiceInfo, error) {
	if n == winsys.ServiceName {
		return w.fakeWin.QueryService(n)
	}
	st, ok := w.svcs[n]
	if !ok {
		st = winsys.StateNotInstalled
	}
	return winsys.ServiceInfo{State: st}, nil
}

func (w *staleWin) QueryServiceConfig(n string) (winsys.ServiceConfig, error) {
	if c, ok := w.cfgs[n]; ok {
		return c, nil
	}
	return winsys.ServiceConfig{}, winsys.ErrNotInstalled
}

func (w *staleWin) StopService(n string, d time.Duration) error {
	if n == winsys.ServiceName {
		return w.fakeWin.StopService(n, d)
	}
	w.stopped = append(w.stopped, n)
	if w.stopErr != nil {
		return w.stopErr
	}
	w.svcs[n] = winsys.StateStopped
	return nil
}

func (w *staleWin) DeleteService(n string) error {
	if n == winsys.ServiceName {
		return w.fakeWin.DeleteService(n)
	}
	w.removed = append(w.removed, n)
	if w.delErr != nil {
		return w.delErr
	}
	delete(w.svcs, n)
	return nil
}

func (w *staleWin) QueryTask(n string) (winsys.TaskInfo, error) { return w.tasks[n], nil }

func (w *staleWin) DeleteTask(n string) error {
	if n == winsys.TaskName {
		return w.fakeWin.DeleteTask(n)
	}
	w.delTasks = append(w.delTasks, n)
	return nil
}

func (w *staleWin) DeleteLocalUser(a string) error {
	if w.userErr != nil {
		return w.userErr
	}
	return w.fakeWin.DeleteLocalUser(a)
}

func stepOf(steps []setup.StepResult, name string) (setup.StepResult, bool) {
	for _, s := range steps {
		if s.Name == name {
			return s, true
		}
	}
	return setup.StepResult{}, false
}

func TestStaleServicesAllRemoved(t *testing.T) {
	w := newStaleWin()
	for i, n := range setup.StaleServiceNames {
		st := winsys.StateStopped
		if i == 0 {
			st = winsys.StateRunning
		}
		w.addOld(n, st)
	}
	steps, warned := setup.RemoveStale(w)
	if warned {
		t.Fatalf("warned: %+v", steps)
	}
	if len(w.removed) != len(setup.StaleServiceNames) {
		t.Fatalf("removed %v", w.removed)
	}
	if len(w.stopped) != 1 || w.stopped[0] != setup.StaleServiceNames[0] {
		t.Fatalf("only the running one is stopped: %v", w.stopped)
	}
	s, _ := stepOf(steps, "stale_service "+setup.StaleServiceNames[0])
	if s.State != "removed" || s.Detail != "found, stopped, removed" {
		t.Fatalf("step %+v", s)
	}
	s, _ = stepOf(steps, "stale_service "+setup.StaleServiceNames[1])
	if s.Detail != "found, removed" {
		t.Fatalf("step %+v", s)
	}
	if u, ok := stepOf(steps, "legacy_service_account"); !ok || u.State != "removed" {
		t.Fatalf("legacy account step %+v", u)
	}
	if len(w.fakeWin.deleted) != 1 || w.fakeWin.deleted[0] != winsys.LegacyServiceAccount {
		t.Fatalf("deleted users %v", w.fakeWin.deleted)
	}
}

func TestStaleAbsentNamesIgnored(t *testing.T) {
	w := newStaleWin()
	steps, warned := setup.RemoveStale(w)
	if warned || len(w.removed) != 0 || len(w.stopped) != 0 || len(w.delTasks) != 0 {
		t.Fatalf("warned=%v removed=%v steps=%+v", warned, w.removed, steps)
	}
	for _, s := range steps {
		if strings.HasPrefix(s.Name, "stale_service") || strings.HasPrefix(s.Name, "stale_task") {
			t.Fatalf("report line for an absent item: %+v", s)
		}
	}
}

func TestStaleFailuresAreWarnings(t *testing.T) {
	w := newStaleWin()
	w.addOld("AamWatchdog", winsys.StateRunning)
	w.stopErr = errors.New("stop timed out")
	steps, warned := setup.RemoveStale(w)
	if !warned {
		t.Fatal("not warned")
	}
	s, _ := stepOf(steps, "stale_service AamWatchdog")
	if s.State != "warning" || !strings.Contains(s.Detail, "stop timed out") {
		t.Fatalf("step %+v", s)
	}
	if len(w.removed) != 0 {
		t.Fatalf("deleted a service that would not stop: %v", w.removed)
	}

	w = newStaleWin()
	w.addOld("AamWatchdog", winsys.StateStopped)
	w.delErr = errors.New("access denied")
	w.userErr = errors.New("user busy")
	steps, warned = setup.RemoveStale(w)
	if !warned {
		t.Fatal("not warned")
	}
	s, _ = stepOf(steps, "stale_service AamWatchdog")
	if s.State != "warning" || !strings.Contains(s.Detail, "access denied") {
		t.Fatalf("step %+v", s)
	}
	if u, _ := stepOf(steps, "legacy_service_account"); u.State != "warning" || !strings.Contains(u.Detail, "user busy") {
		t.Fatalf("user step %+v", u)
	}
}

// A listed name that is not AAM Backup (AamF4Rig under Desktop\development) is kept, and an AAM Merger-like
// service is never touched.
func TestStaleKeepsOtherPrograms(t *testing.T) {
	w := newStaleWin()
	w.svcs["AamF4Rig"] = winsys.StateStopped
	w.cfgs["AamF4Rig"] = winsys.ServiceConfig{DisplayName: "AAM F4 Rig (isolated)",
		BinaryPath: `"C:\Users\Administrator\Desktop\development\deploy\bin\nssm.exe"`}
	w.svcs["AamMerger"] = winsys.StateRunning
	w.cfgs["AamMerger"] = winsys.ServiceConfig{DisplayName: "AAM Merger", BinaryPath: `C:\AAMMerger\merger.exe`}
	w.svcs["AamLab_L02"] = winsys.StateRunning
	w.cfgs["AamLab_L02"] = winsys.ServiceConfig{DisplayName: "AAM Backup LAB L02", BinaryPath: `C:\AAMBackup\aam.exe`}
	steps, warned := setup.RemoveStale(w)
	if warned || len(w.removed) != 0 || len(w.stopped) != 0 {
		t.Fatalf("touched: removed %v stopped %v", w.removed, w.stopped)
	}
	s, _ := stepOf(steps, "stale_service AamF4Rig")
	if s.State != "kept" || !strings.Contains(s.Detail, "kept: not an AAM Backup service (AAM F4 Rig (isolated)") {
		t.Fatalf("step %+v", s)
	}
}

func TestStaleDisplayNameOrPathProves(t *testing.T) {
	w := newStaleWin()
	w.svcs["AamChaosAgent"] = winsys.StateStopped
	w.cfgs["AamChaosAgent"] = winsys.ServiceConfig{DisplayName: "CHAOS Backup Agent (test)",
		BinaryPath: `C:\AAMBackup\deploy\bin\nssm.exe`}
	w.svcs["AamBackupAgent"] = winsys.StateStopped
	w.cfgs["AamBackupAgent"] = winsys.ServiceConfig{DisplayName: "AAM Backup Agent", BinaryPath: `D:\x\nssm.exe`}
	w.svcs["AamPrefectServer"] = winsys.StateStopped
	w.cfgs["AamPrefectServer"] = winsys.ServiceConfig{DisplayName: "AAM Prefect Server",
		BinaryPath: `"C:\Program Files\AAM Backup_pre_v1_x\bin\p.exe" -a`}
	setup.RemoveStale(w)
	if len(w.removed) != 3 {
		t.Fatalf("removed %v", w.removed)
	}
}

func TestStaleLegacyUserKeptWhileInUse(t *testing.T) {
	w := newStaleWin()
	w.svcs["AamF4Rig"] = winsys.StateStopped
	w.cfgs["AamF4Rig"] = winsys.ServiceConfig{DisplayName: "AAM F4 Rig", BinaryPath: `C:\dev\nssm.exe`,
		Account: `.\AamBackupSvc`}
	steps, _ := setup.RemoveStale(w)
	if len(w.fakeWin.deleted) != 0 {
		t.Fatalf("deleted user while in use: %v", w.fakeWin.deleted)
	}
	if u, _ := stepOf(steps, "legacy_service_account"); u.State != "kept" {
		t.Fatalf("user step %+v", u)
	}
	// The current service still on the old account also keeps it.
	w = newStaleWin()
	w.cfgs[winsys.ServiceName] = winsys.ServiceConfig{Account: `.\AamBackupSvc`}
	setup.RemoveStale(w)
	if len(w.fakeWin.deleted) != 0 {
		t.Fatalf("deleted user used by AamBackup: %v", w.fakeWin.deleted)
	}
}

func TestStaleTasks(t *testing.T) {
	w := newStaleWin()
	w.tasks[`\AAM Seed Test Files`] = winsys.TaskInfo{Exists: true, ExecPath: `C:\AAMBackup\deploy\bin\python.exe`}
	steps, _ := setup.RemoveStale(w)
	if len(w.delTasks) != 1 {
		t.Fatalf("delTasks %v", w.delTasks)
	}
	if s, _ := stepOf(steps, `stale_task \AAM Seed Test Files`); s.State != "removed" {
		t.Fatalf("step %+v", s)
	}
	w = newStaleWin()
	w.tasks[`\AAM Seed Test Files`] = winsys.TaskInfo{Exists: true, ExecPath: `C:\Other\run.exe`}
	steps, _ = setup.RemoveStale(w)
	if len(w.delTasks) != 0 {
		t.Fatalf("deleted a foreign task: %v", w.delTasks)
	}
	if s, _ := stepOf(steps, `stale_task \AAM Seed Test Files`); s.State != "kept" {
		t.Fatalf("step %+v", s)
	}
}

func TestReportTakeover(t *testing.T) {
	w := newStaleWin()
	if got := setup.ReportTakeover(w); len(got) != 0 {
		t.Fatalf("fresh install reported %+v", got)
	}
	w.cfgs[winsys.ServiceName] = winsys.ServiceConfig{StartType: "disabled", Account: `.\AamBackupSvc`}
	got := setup.ReportTakeover(w)
	if len(got) != 1 || got[0].Detail != `existing service reconfigured: was Disabled, account .\AamBackupSvc` {
		t.Fatalf("got %+v", got)
	}
}

// installWith runs the fixture's install with w as the Windows seam.
func installWith(t *testing.T, f *installFixture, w setup.WinOps, a setup.Answers) setup.Result {
	t.Helper()
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	ans := filepath.Join(f.base, "answers2.json")
	if err := os.WriteFile(ans, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return setup.Install(context.Background(), setup.Deps{Win: w, Paths: f.p, Secrets: f.sec, Probes: okProbes},
		setup.Options{AnswersPath: ans, Quiet: true})
}

// Install puts the takeover and the removals into its report and stays exit 0 with a warning.
func TestInstallReportsStaleCleanup(t *testing.T) {
	f := newInstallFixture(t)
	w := newStaleWin()
	w.fakeWin = f.fw
	w.addOld("AamWatchdog", winsys.StateStopped)
	w.addOld("AamChaosAgent", winsys.StateStopped)
	w.delErr = errors.New("marked for deletion")
	w.cfgs[winsys.ServiceName] = winsys.ServiceConfig{StartType: "disabled", Account: `.\AamBackupSvc`}
	b := f.minimalAnswers()
	res := installWith(t, f, w, b)
	if res.Exit != 0 || !res.Warned {
		t.Fatalf("exit %d warned %v: %s", res.Exit, res.Warned, res.Report)
	}
	for _, want := range []string{
		`existing service reconfigured: was Disabled, account .\AamBackupSvc`,
		"stale_service AamWatchdog: warning",
		"marked for deletion",
	} {
		if !strings.Contains(res.Report, want) {
			t.Errorf("report lacks %q:\n%s", want, res.Report)
		}
	}
}
