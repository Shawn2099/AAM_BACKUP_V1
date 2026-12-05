package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/winsys"
)

// Package S1 of the 2.1 plan: upgrade and rollback safety (#58, #59, #55, #80 L3).

// scriptedWin answers QueryService from a script of states (the last one repeats) and records every ACL argv
// and the watchdog task spec.
type scriptedWin struct {
	lifecycleFakeWin
	states   []winsys.State
	argvs    [][]string
	ownerErr error
	task     winsys.TaskSpec
}

func (f *scriptedWin) QueryService(name string) (winsys.ServiceInfo, error) {
	if len(f.states) == 0 {
		return f.lifecycleFakeWin.QueryService(name)
	}
	st := f.states[0]
	if len(f.states) > 1 {
		f.states = f.states[1:]
	}
	f.queries++
	return winsys.ServiceInfo{State: st}, nil
}

func (f *scriptedWin) ApplyACL(_ context.Context, argvs [][]string) error {
	for _, a := range argvs {
		f.argvs = append(f.argvs, a)
		for _, x := range a {
			if x == "/setowner" && f.ownerErr != nil {
				return f.ownerErr
			}
		}
	}
	return nil
}

func (f *scriptedWin) RegisterTask(spec winsys.TaskSpec) error {
	f.task = spec
	return nil
}

// countWaits replaces startCheckSleep for one test and returns a pointer to the number of waits.
func countWaits(t *testing.T) *int {
	t.Helper()
	n := 0
	startCheckSleep = func(_ context.Context, d time.Duration) error {
		if d != startCheckEvery {
			t.Errorf("wait %s, want %s", d, startCheckEvery)
		}
		n++
		return nil
	}
	t.Cleanup(func() { startCheckSleep = noWait })
	return &n
}

// rep returns n copies of state st.
func rep(st winsys.State, n int) []winsys.State {
	out := make([]winsys.State, n)
	for i := range out {
		out[i] = st
	}
	return out
}

// #58: the pure polling rule. RUNNING three checks in a row, 5 s apart, within 60 s.
func TestS1_CheckStaysRunning(t *testing.T) {
	R, S, P := winsys.StateRunning, winsys.StateStopped, winsys.StateStartPending
	cases := []struct {
		name      string
		states    []winsys.State
		wantOK    bool
		wantWaits int
		wantIn    string
	}{
		{"running at once", []winsys.State{R}, true, 2, ""},
		{"start pending then running", []winsys.State{P, P, P, R}, true, 5, ""},
		{"running, crash, recovered by the SCM", []winsys.State{R, R, S, S, R}, true, 6, ""},
		{"crashes after starting", []winsys.State{R, S}, false, 12, "STOPPED"},
		{"never leaves start pending", []winsys.State{P}, false, 36, "START_PENDING"},
		// #100: a service held in START_PENDING (backup.lock held, retried once per 60 s tick) may take up to
		// 180 s; a STOPPED service still fails at 60 s.
		{"start pending past 60 s then running", append(rep(P, 20), R, R, R), true, 22, ""},
		{"start pending to 60 s then stopped", append(rep(P, 12), S), false, 12, "STOPPED"},
		{"start pending past 60 s then stopped", append(rep(P, 20), S), false, 20, "STOPPED"},
		{"running only on the last two checks", []winsys.State{S, S, S, S, S, S, S, S, S, S, S, R}, false, 12, "STOPPED"},
		{"running on the last three checks", []winsys.State{S, S, S, S, S, S, S, S, S, S, R}, true, 12, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			waits := countWaits(t)
			fw := &scriptedWin{states: append([]winsys.State(nil), tc.states...)}
			err := checkStaysRunning(context.Background(), fw)
			if (err == nil) != tc.wantOK {
				t.Fatalf("err = %v, want ok=%v", err, tc.wantOK)
			}
			if *waits != tc.wantWaits {
				t.Errorf("waits = %d, want %d", *waits, tc.wantWaits)
			}
			if err != nil && !strings.Contains(err.Error(), tc.wantIn) {
				t.Errorf("err = %v, want it to name %q", err, tc.wantIn)
			}
		})
	}
}

// #58 through the real Upgrade: a new exe that stops right after starting is stopped, the old binaries and the
// earlier rollback copy are put back, the old service is started and checked, and the upgrade exits 1 with
// the plain line.
func TestS1_UpgradeNewVersionNotRunningRollsBack(t *testing.T) {
	p, newBin := upgradeFixture(t)
	writeFile(t, p.AamExePrev(), "older-aam")
	fw := &lifecycleFakeWin{elevated: true, crashStarts: 1}
	res := doUpgrade(p, fw, newBin)
	if res.Exit != 1 {
		t.Fatalf("exit %d, want 1; report:\n%s", res.Exit, res.Report)
	}
	if !strings.Contains(res.Report, NewVersionNotRunning) {
		t.Errorf("report lacks %q:\n%s", NewVersionNotRunning, res.Report)
	}
	if !strings.Contains(res.Report, "start_check: failed") || !strings.Contains(res.Report, "installed the previous version again") {
		t.Errorf("report lacks the failed check or the rollback step:\n%s", res.Report)
	}
	for path, want := range map[string]string{p.AamExe(): "old-aam", p.RcloneExe(): "old-rclone", p.AamExePrev(): "older-aam"} {
		if got := readStr(t, path); got != want {
			t.Errorf("%s = %q, want %q", filepath.Base(path), got, want)
		}
	}
	if _, err := os.Stat(p.AamExePrev() + ".keep"); !os.IsNotExist(err) {
		t.Errorf(".keep left behind (err=%v)", err)
	}
	// start, check fails, stop the new one, start the old one (and it stays running).
	got := strings.Join(serviceOps(fw.ops), ",")
	if want := "stop_service,start_service,stop_service,start_service"; got != want {
		t.Errorf("service ops = %s, want %s", got, want)
	}
	if !fw.started || fw.starts != 2 {
		t.Errorf("old service not left running: started=%v starts=%d", fw.started, fw.starts)
	}
	if _, err := os.Stat(p.MaintenanceFlag()); !os.IsNotExist(err) {
		t.Errorf("maintenance.flag left behind (err=%v)", err)
	}
}

// #58: when the old version does not stay running either, the report does not claim it is running.
func TestS1_UpgradeOldVersionAlsoNotRunning(t *testing.T) {
	p, newBin := upgradeFixture(t)
	fw := &lifecycleFakeWin{elevated: true, crashStarts: 2}
	res := doUpgrade(p, fw, newBin)
	if res.Exit != 1 {
		t.Fatalf("exit %d, want 1", res.Exit)
	}
	if strings.Contains(res.Report, NewVersionNotRunning) {
		t.Errorf("report claims the previous version is running:\n%s", res.Report)
	}
	if !strings.Contains(res.Report, "did not stay running either") || !strings.Contains(res.Report, "UNKNOWN STATE") {
		t.Errorf("report does not say the old version failed too:\n%s", res.Report)
	}
	if got := readStr(t, p.AamExe()); got != "old-aam" {
		t.Errorf("aam.exe = %q, want old-aam", got)
	}
}

// #58: a re-staged build that is already installed swaps nothing, so the line must not say it put anything back.
func TestS1_UpgradeSameBuildNotRunning(t *testing.T) {
	p, newBin := upgradeFixture(t)
	writeFile(t, p.AamExe(), "new-aam")
	writeFile(t, p.RcloneExe(), "new-rclone")
	writeFile(t, p.AamExePrev(), "old-aam")
	writeFile(t, p.RcloneExePrev(), "old-rclone")
	fw := &lifecycleFakeWin{elevated: true, crashStarts: 1}
	res := doUpgrade(p, fw, newBin)
	if res.Exit != 1 {
		t.Fatalf("exit %d, want 1", res.Exit)
	}
	if !strings.Contains(res.Report, SameVersionNotRunning) || strings.Contains(res.Report, NewVersionNotRunning) {
		t.Errorf("wrong result line:\n%s", res.Report)
	}
	if got := readStr(t, p.AamExePrev()); got != "old-aam" {
		t.Errorf("aam.exe.prev = %q, want old-aam kept", got)
	}
}

// #58: a healthy start passes the check (three RUNNING answers), exits 0 and only then removes the .keep copies.
func TestS1_UpgradeHealthyStartRemovesKeep(t *testing.T) {
	p, newBin := upgradeFixture(t)
	writeFile(t, p.AamExePrev(), "older-aam")
	waits := countWaits(t)
	fw := &lifecycleFakeWin{elevated: true}
	res := doUpgrade(p, fw, newBin)
	if res.Exit != 0 {
		t.Fatalf("exit %d; report:\n%s", res.Exit, res.Report)
	}
	if !strings.Contains(res.Report, "start_check: done") {
		t.Errorf("report lacks the start check:\n%s", res.Report)
	}
	if *waits != startCheckRuns-1 {
		t.Errorf("waits = %d, want %d", *waits, startCheckRuns-1)
	}
	if _, err := os.Stat(p.AamExePrev() + ".keep"); !os.IsNotExist(err) {
		t.Errorf(".keep not removed (err=%v)", err)
	}
	if got := readStr(t, p.AamExe()); got != "new-aam" {
		t.Errorf("aam.exe = %q, want new-aam", got)
	}
	if got := readStr(t, p.AamExePrev()); got != "old-aam" {
		t.Errorf("aam.exe.prev = %q, want old-aam", got)
	}
}

// #58 --bin-dir: the new exe runs from the staging folder, so Paths.Bin (the installed folder) differs from the
// folder that holds the new files. The files land in Paths.Bin, and the service and the watchdog task point
// at Paths.Bin\aam.exe, never at the staging folder.
func TestS1_UpgradeFromStagingFolderPointsServiceAtBin(t *testing.T) {
	p, newBin := upgradeFixture(t)
	fw := &scriptedWin{lifecycleFakeWin: lifecycleFakeWin{elevated: true}}
	res := doUpgrade(p, fw, newBin)
	if res.Exit != 0 {
		t.Fatalf("exit %d; report:\n%s", res.Exit, res.Report)
	}
	if fw.lastSvc.BinaryPath != p.AamExe() {
		t.Errorf("service binary = %q, want %q", fw.lastSvc.BinaryPath, p.AamExe())
	}
	if fw.task.Exe != p.AamExe() {
		t.Errorf("task exe = %q, want %q", fw.task.Exe, p.AamExe())
	}
	if got := readStr(t, p.AamExe()); got != "new-aam" {
		t.Errorf("aam.exe = %q", got)
	}
	if got := readStr(t, filepath.Join(newBin, "aam.exe")); got != "new-aam" {
		t.Errorf("staging aam.exe changed: %q", got)
	}
}

// #80 L3: a failed state query is returned; the service is not started blind.
func TestS1_StartFreshQueryErrorIsReturned(t *testing.T) {
	fw := &lifecycleFakeWin{queryErr: errors.New("scm unreachable")}
	err := startFresh(fw, time.Second)
	if err == nil || !strings.Contains(err.Error(), "scm unreachable") {
		t.Fatalf("err = %v, want the query error", err)
	}
	if len(fw.ops) != 0 {
		t.Errorf("ops = %v, want none", fw.ops)
	}
}

// #59: the swap never leaves the machine without aam.exe.
func TestS1_SwapPrevBinary(t *testing.T) {
	boom := errors.New("access denied")
	cases := []struct {
		name     string
		failAt   map[int]bool // rename call numbers (1-based) that fail
		wantErr  bool
		wantCur  string
		wantText []string
	}{
		{"both renames work", nil, false, "prev", nil},
		{"second rename fails: current put back", map[int]bool{2: true}, true, "cur", []string{"was left in place"}},
		{"second and undo fail: recovery command", map[int]bool{2: true, 3: true}, true, "", []string{"is missing", `ren "`, `aam.exe.new-discard" aam.exe`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cur := filepath.Join(dir, "aam.exe")
			prev := cur + ".prev"
			writeFile(t, cur, "cur")
			writeFile(t, prev, "prev")
			n := 0
			renameFile = func(a, b string) error {
				n++
				if tc.failAt[n] {
					return boom
				}
				return os.Rename(a, b)
			}
			t.Cleanup(func() { renameFile = os.Rename })
			err := swapPrevBinary(cur, prev)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %v", err, tc.wantErr)
			}
			if tc.wantCur != "" {
				if got := readStr(t, cur); got != tc.wantCur {
					t.Errorf("aam.exe = %q, want %q", got, tc.wantCur)
				}
			}
			for _, s := range tc.wantText {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("err = %v, want it to contain %q", err, s)
				}
			}
			if strings.Contains(tc.name, "recovery") && !strings.Contains(err.Error(), cur+".new-discard") {
				t.Errorf("err does not name the discard file: %v", err)
			}
		})
	}
}

// #59 through the real Rollback: a failed swap leaves aam.exe in place and the report says so.
func TestS1_RollbackSwapFailureKeepsAamExe(t *testing.T) {
	p, _ := upgradeFixture(t)
	writeFile(t, p.AamExePrev(), "prev-aam")
	n := 0
	renameFile = func(a, b string) error {
		n++
		if n == 2 {
			return errors.New("access denied")
		}
		return os.Rename(a, b)
	}
	t.Cleanup(func() { renameFile = os.Rename })
	res := Rollback(context.Background(), Deps{Paths: p, Win: &lifecycleFakeWin{elevated: true}, Now: time.Now}, RollbackOptions{})
	if res.Exit == 0 {
		t.Fatalf("exit 0 on a failed swap")
	}
	if got := readStr(t, p.AamExe()); got != "old-aam" {
		t.Errorf("aam.exe = %q, want old-aam still there", got)
	}
	if !strings.Contains(res.Report, "swap_aam: failed") || !strings.Contains(res.Report, "left in place") ||
		!strings.Contains(res.Report, "service is stopped") || !strings.Contains(res.Report, "sc start "+winsys.ServiceName) {
		t.Errorf("report:\n%s", res.Report)
	}
}

// #55: the owner step runs after the grants; a failure is a warning step and never fails the grants.
func TestS1_ApplyRootACLOwnerStep(t *testing.T) {
	for _, fail := range []bool{false, true} {
		fw := &scriptedWin{}
		if fail {
			fw.ownerErr = errors.New("icacls exit 5: Access is denied.")
		}
		step, warned, err := applyRootACL(context.Background(), fw, `C:\ProgramData\AAM`)
		if err != nil {
			t.Fatalf("fail=%v: err = %v", fail, err)
		}
		if n := len(fw.argvs); n != 4 || fw.argvs[n-1][1] != "/setowner" {
			t.Fatalf("argvs = %v, want the three grants then /setowner", fw.argvs)
		}
		if warned != fail || (fail && step.State != "warning") || (!fail && step.State != "done") {
			t.Errorf("fail=%v: step %+v warned %v", fail, step, warned)
		}
		if err := ApplyRootACL(context.Background(), fw, `C:\ProgramData\AAM`); err != nil {
			t.Errorf("fail=%v: ApplyRootACL err = %v, want nil (owner step is a warning)", fail, err)
		}
	}
}

// #55 through the real Upgrade: a failed owner step ends exit 0 with the warning in the report.
func TestS1_UpgradeOwnerStepFailureIsWarning(t *testing.T) {
	p, newBin := upgradeFixture(t)
	fw := &scriptedWin{lifecycleFakeWin: lifecycleFakeWin{elevated: true}, ownerErr: errors.New("icacls exit 5")}
	res := doUpgrade(p, fw, newBin)
	if res.Exit != 0 || !res.Warned {
		t.Fatalf("exit %d warned %v, want 0 and warned; report:\n%s", res.Exit, res.Warned, res.Report)
	}
	if !strings.Contains(res.Report, "root_owner: warning") {
		t.Errorf("report lacks the owner warning:\n%s", res.Report)
	}
	fw2 := &scriptedWin{lifecycleFakeWin: lifecycleFakeWin{elevated: true}}
	p2, newBin2 := upgradeFixture(t)
	res2 := doUpgrade(p2, fw2, newBin2)
	if res2.Exit != 0 || res2.Warned || !strings.Contains(res2.Report, "root_owner: done") {
		t.Errorf("healthy owner step: exit %d warned %v report:\n%s", res2.Exit, res2.Warned, res2.Report)
	}
}

func serviceOps(ops []string) []string {
	var out []string
	for _, o := range ops {
		if o == "stop_service" || o == "start_service" {
			out = append(out, o)
		}
	}
	return out
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}
