package nas

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/winsys"
)

// Shutdown tests (spec 12 s13 NAS-029..035, NAS-044, and the DestIsLocal guard of s6.9 step 5).
// Nothing here spawns shutdown.exe or sends a packet: every shutdown goes through the RunTool
// fake of shutRig, and the port 445 answers come from fakewin.

// shutTool is one RunTool call as the fake received it.
type shutTool struct {
	name  string
	args  []string
	limit time.Duration
}

// shutRig is a nasRig wired for Finish. RunTool records the call and returns result (exit 0
// by default). LocalAddrs and LookupIP are fixed, so DestIsLocal never reads this machine's
// interfaces or the real DNS.
type shutRig struct {
	*nasRig
	runDir string
	tools  []shutTool
	result winsys.ToolResult
}

// shutLocalIP is an address of this machine in the fake, distinct from the NAS (10.0.0.5).
var shutLocalIP = net.ParseIP("192.168.1.20")

// shutLocalHostname is the hostname of this machine in the fake.
const shutLocalHostname = "AAMBOX"

// newShutRig builds a Finish-ready target: shutdown after backup on, the NAS flag fresh, and
// every side effect faked. mut may change Options before New.
func newShutRig(t *testing.T, mut func(*Options)) *shutRig {
	t.Helper()
	sr := &shutRig{runDir: t.TempDir()}
	sr.nasRig = newNASRig(t, func(o *Options) {
		o.ShutdownAfterBackup = true
		o.Deps.RunTool = sr.runTool
		o.Deps.LocalAddrs = shutLocalAddrs
		o.Deps.LookupIP = shutNoDNS
		if mut != nil {
			mut(o)
		}
	})
	// Ordered WNet wrapper, so a test can check that the cancel follows the shutdown call.
	sr.smb.deps.WNet = shutOrderWNet{rig: sr.nasRig}
	sr.settings.values[nasTestFlagKey] = shutFreshFlag()
	return sr
}

// runTool is the fake RunSystemTool. It never spawns anything.
func (sr *shutRig) runTool(ctx context.Context, name string, args []string, limit time.Duration) winsys.ToolResult {
	_ = ctx
	sr.tools = append(sr.tools, shutTool{name: name, args: append([]string(nil), args...), limit: limit})
	sr.events = append(sr.events, "tool:"+name)
	return sr.result
}

// input returns the FinishInput of a fully good occurrence: every pass good, no retry pending.
func (sr *shutRig) input() FinishInput {
	return FinishInput{AllPassesGood: true, RetryPending: false, RunDir: sr.runDir}
}

// shutOrderWNet records every WNet call into the rig's event list, so ordering against the
// shutdown call is testable. It delegates to the recording WNet of the rig.
type shutOrderWNet struct{ rig *nasRig }

func (w shutOrderWNet) Add(remote, user, password string, explicit bool) error {
	return w.rig.wnet.Add(remote, user, password, explicit)
}

func (w shutOrderWNet) Cancel(remote string, force bool) error {
	w.rig.events = append(w.rig.events, "wnet:cancel")
	return w.rig.wnet.Cancel(remote, force)
}

// shutGetErrSettings fails every Get and delegates Set (the settings_unreadable case).
type shutGetErrSettings struct {
	inner *fakeSettings
	err   error
}

func (g shutGetErrSettings) Get(context.Context, string) (string, bool, error) {
	return "", false, g.err
}

func (g shutGetErrSettings) Set(ctx context.Context, key, value string) error {
	return g.inner.Set(ctx, key, value)
}

// shutLocalAddrs is the fake of this machine: one address and one hostname.
func shutLocalAddrs() ([]net.IP, string, error) {
	return []net.IP{shutLocalIP}, shutLocalHostname, nil
}

// shutNoDNS fails every lookup, so a test that reaches DNS by mistake fails loudly.
func shutNoDNS(_ context.Context, host string) ([]net.IP, error) {
	return nil, errors.New("shutdown test: unexpected DNS lookup for " + host)
}

// shutFlagAt formats a nas_woken_by_us value for ts, as Prepare writes it (RFC 3339, IST).
func shutFlagAt(ts time.Time) string {
	return ts.In(nasTestIST).Format(time.RFC3339)
}

// shutFreshFlag is a flag set one hour before the fake clock: well inside the 36 h window.
func shutFreshFlag() string {
	return shutFlagAt(nasTestStart.Add(-time.Hour))
}

// shutCancelCount counts the forced WNet cancels of the NAS share.
func shutCancelCount(r *nasRig) int {
	n := 0
	for _, op := range r.wnet.ops {
		if op.op == "Cancel" && op.remote == nasTestShareRoot && op.force {
			n++
		}
	}
	return n
}

// NAS-029: Finish checks its skip conditions in the order of spec 12 s6.9. The first hit is
// the result; nothing runs, Attempted is false, Exit is -1, RunTool is never called.
func TestNAS029_FinishSkipOrder(t *testing.T) {
	type skipCase struct {
		name string
		opt  func(*Options)
		in   func(*FinishInput)
		prep func(*shutRig)
		want string
	}
	cases := []skipCase{
		{
			name: "retry_pending alone",
			in:   func(in *FinishInput) { in.RetryPending = true },
			want: "retry_pending",
		},
		{
			name: "shutdown_off alone",
			opt:  func(o *Options) { o.ShutdownAfterBackup = false },
			want: "shutdown_off",
		},
		{
			name: "settings_unreadable alone",
			prep: func(sr *shutRig) {
				sr.smb.deps.Settings = shutGetErrSettings{inner: sr.settings, err: errors.New("store locked")}
			},
			want: "settings_unreadable",
		},
		{
			name: "not_woken_by_us alone",
			prep: func(sr *shutRig) { delete(sr.settings.values, nasTestFlagKey) },
			want: "not_woken_by_us",
		},
		{
			name: "woken_flag_expired alone",
			prep: func(sr *shutRig) {
				sr.settings.values[nasTestFlagKey] = shutFlagAt(nasTestStart.Add(-37 * time.Hour))
			},
			want: "woken_flag_expired",
		},
		{
			name: "not_all_good alone",
			in:   func(in *FinishInput) { in.AllPassesGood = false },
			want: "not_all_good",
		},
		{
			name: "host_is_local alone",
			opt:  func(o *Options) { o.Path = `\\127.0.0.1\b\Data` },
			want: "host_is_local",
		},
		{
			name: "host_check_failed alone",
			prep: func(sr *shutRig) {
				sr.smb.deps.LocalAddrs = func() ([]net.IP, string, error) {
					return nil, "", errors.New("no interface table")
				}
			},
			want: "host_check_failed",
		},
		{
			name: "retry_pending and shutdown_off together",
			opt:  func(o *Options) { o.ShutdownAfterBackup = false },
			in:   func(in *FinishInput) { in.RetryPending = true },
			want: "retry_pending",
		},
		{
			name: "not_all_good before host_is_local",
			opt:  func(o *Options) { o.Path = `\\127.0.0.1\b\Data` },
			in:   func(in *FinishInput) { in.AllPassesGood = false },
			want: "not_all_good",
		},
		{
			name: "not_woken_by_us before not_all_good",
			prep: func(sr *shutRig) { delete(sr.settings.values, nasTestFlagKey) },
			in:   func(in *FinishInput) { in.AllPassesGood = false },
			want: "not_woken_by_us",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sr := newShutRig(t, tc.opt)
			if tc.prep != nil {
				tc.prep(sr)
			}
			in := sr.input()
			if tc.in != nil {
				tc.in(&in)
			}
			res, err := sr.smb.Finish(context.Background(), in)
			if res.Skipped != tc.want {
				t.Errorf("Skipped = %q, want %q", res.Skipped, tc.want)
			}
			if res.Attempted {
				t.Errorf("Attempted = true, want false for a skipped Finish")
			}
			if res.Verified {
				t.Errorf("Verified = true, want false for a skipped Finish")
			}
			if res.Exit != -1 {
				t.Errorf("Exit = %d, want -1 when shutdown.exe did not run", res.Exit)
			}
			if err != nil {
				t.Errorf("error = %v, want nil for a skipped Finish (a skip is not a failed shutdown)", err)
			}
			if len(sr.tools) != 0 {
				t.Errorf("RunTool calls = %+v, want none", sr.tools)
			}
		})
	}
}

// NAS-030: ShutdownArgs builds the eight-element argv of spec 12 s6.9 step 6.
func TestNAS030_ShutdownArgs(t *testing.T) {
	want := []string{"/m", `\\nas01`, "/s", "/t", "60", "/f", "/c", "AAM Backup finished"}
	got := ShutdownArgs("nas01")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ShutdownArgs(nas01) = %q, want %q", got, want)
	}
	if len(got) != 8 {
		t.Errorf("len = %d, want 8 (the comment is one element)", len(got))
	}
}

// NAS-031: the shutdown exit decides what follows. 0 and 1190 (already scheduled) are accepted
// and verified. 5 is refused: no verify, Error names the exit and the first stderr line. A spawn
// error or a timeout is "did not run", and no verify runs either.
func TestNAS031_ShutdownExitCodes(t *testing.T) {
	cases := []struct {
		name     string
		res      winsys.ToolResult
		verified bool   // true: accepted, 445 closed, Verified
		errSub   string // required substring of Error when not verified
	}{
		{name: "exit 0 accepted", res: winsys.ToolResult{Exit: 0}, verified: true},
		{name: "exit 1190 already scheduled accepted", res: winsys.ToolResult{Exit: 1190}, verified: true},
		{
			name:   "exit 5 refused",
			res:    winsys.ToolResult{Exit: 5, Stderr: "Access is denied.\r\nsecond line"},
			errSub: "shutdown refused (exit 5): Access is denied.",
		},
		{
			name:   "spawn error",
			res:    winsys.ToolResult{Exit: -1, SpawnErr: errors.New("file not found")},
			errSub: "shutdown command did not run",
		},
		{
			name:   "timeout",
			res:    winsys.ToolResult{Exit: -1, TimedOut: true},
			errSub: "shutdown command did not run",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sr := newShutRig(t, nil)
			sr.result = tc.res
			sr.script445("F")
			res, err := sr.smb.Finish(context.Background(), sr.input())
			if len(sr.tools) != 1 {
				t.Fatalf("RunTool calls = %d, want 1", len(sr.tools))
			}
			if !res.Attempted {
				t.Errorf("Attempted = false, want true (shutdown.exe was run)")
			}
			if res.Exit != tc.res.Exit {
				t.Errorf("Exit = %d, want %d", res.Exit, tc.res.Exit)
			}
			if tc.verified {
				if err != nil {
					t.Errorf("error = %v, want nil", err)
				}
				if !res.Verified {
					t.Errorf("Verified = false, want true (445 closed)")
				}
				return
			}
			if res.Verified {
				t.Errorf("Verified = true, want false")
			}
			if err == nil {
				t.Errorf("error = nil, want non-nil (shutdown not verified)")
			}
			if !strings.Contains(res.Error, tc.errSub) {
				t.Errorf("Error = %q, want it to contain %q", res.Error, tc.errSub)
			}
			if n := len(sr.fw.Calls("Ports")); n != 0 {
				t.Errorf("port 445 dials = %d, want 0 (verify must not run after a refused or missing shutdown)", n)
			}
		})
	}
}

// NAS-032: verify polls port 445. Two closed answers in a row verify, a closed run is counted
// from the last open answer, and a NAS that stays up is not verified once ShutdownVerifyTimeout
// has passed.
func TestNAS032_VerifyPolling(t *testing.T) {
	cases := []struct {
		name         string
		pattern      string // dial answers, T = open, F = closed; the last answer repeats
		wantVerified bool
		wantDials    int // exact dial count when verified; 0 = not checked
	}{
		{name: "20 open then 2 closed", pattern: strings.Repeat("T", 20) + "FF", wantVerified: true, wantDials: 22},
		{name: "open closed open closed closed", pattern: "TFTFF", wantVerified: true, wantDials: 5},
		{name: "always open", pattern: "T", wantVerified: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sr := newShutRig(t, nil)
			sr.script445(tc.pattern)
			res, err := sr.smb.Finish(context.Background(), sr.input())
			if res.Verified != tc.wantVerified {
				t.Fatalf("Verified = %v, want %v (Error %q)", res.Verified, tc.wantVerified, res.Error)
			}
			if tc.wantVerified {
				if err != nil {
					t.Errorf("error = %v, want nil", err)
				}
				if tc.wantDials != 0 {
					if n := len(sr.fw.Calls("Ports")); n != tc.wantDials {
						t.Errorf("port 445 dials = %d, want %d", n, tc.wantDials)
					}
				}
				return
			}
			if err == nil {
				t.Errorf("error = nil, want non-nil after the verify timeout")
			}
			if !strings.Contains(res.Error, "still answers on port 445") {
				t.Errorf("Error = %q, want the still-answers text", res.Error)
			}
			if elapsed := sr.clock.Now().Sub(nasTestStart); elapsed < shutdownVerifyTimeout {
				t.Errorf("verify gave up after %v, want at least ShutdownVerifyTimeout %v", elapsed, shutdownVerifyTimeout)
			}
		})
	}
}

// NAS-033: the forced WNet cancel runs after the shutdown when the shutdown was run and
// verified, and after any skip except retry_pending. A retry_pending skip leaves the session.
func TestNAS033_WNetCancelAfterFinish(t *testing.T) {
	cases := []struct {
		name       string
		in         func(*FinishInput)
		verified   bool // the shutdown ran and was verified
		wantCancel bool
	}{
		{name: "verified", verified: true, wantCancel: true},
		{name: "skipped not_all_good", in: func(in *FinishInput) { in.AllPassesGood = false }, wantCancel: true},
		{name: "skipped retry_pending", in: func(in *FinishInput) { in.RetryPending = true }, wantCancel: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sr := newShutRig(t, nil)
			sr.script445("F")
			in := sr.input()
			if tc.in != nil {
				tc.in(&in)
			}
			if _, err := sr.smb.Finish(context.Background(), in); tc.verified && err != nil {
				t.Fatalf("Finish: %v", err)
			}
			n := shutCancelCount(sr.nasRig)
			if tc.wantCancel && n != 1 {
				t.Errorf("forced WNet cancels of %s = %d, want 1", nasTestShareRoot, n)
			}
			if !tc.wantCancel && n != 0 {
				t.Errorf("forced WNet cancels = %d, want 0", n)
			}
			if tc.verified {
				toolAt := sr.indexOf(func(e string) bool { return e == "tool:shutdown" })
				cancelAt := sr.indexOf(func(e string) bool { return e == "wnet:cancel" })
				if toolAt < 0 || cancelAt < 0 || cancelAt < toolAt {
					t.Errorf("event order: tool at %d, cancel at %d; want the cancel after the shutdown call", toolAt, cancelAt)
				}
			}
		})
	}
}

// NAS-034: an attempted shutdown appends exactly one commands.jsonl line in the run folder,
// with step "shutdown" and the argv of NAS-030 after the program name.
func TestNAS034_CommandsJSONL(t *testing.T) {
	sr := newShutRig(t, nil)
	sr.script445("F")
	if _, err := sr.smb.Finish(context.Background(), sr.input()); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(sr.runDir, "commands.jsonl"))
	if err != nil {
		t.Fatalf("commands.jsonl not written: %v", err)
	}
	var lines []string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 {
		t.Fatalf("commands.jsonl has %d lines, want 1", len(lines))
	}
	var rec struct {
		Step string   `json:"step"`
		Argv []string `json:"argv"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatalf("commands.jsonl line is not JSON: %v", err)
	}
	if rec.Step != "shutdown" {
		t.Errorf("step = %q, want %q", rec.Step, "shutdown")
	}
	// The NAS host of the rig is 10.0.0.5. The program name leads the argv, as in every other
	// commands.jsonl record.
	want := []string{"shutdown", "/m", `\\10.0.0.5`, "/s", "/t", "60", "/f", "/c", "AAM Backup finished"}
	if !reflect.DeepEqual(rec.Argv, want) {
		t.Errorf("argv = %q, want %q", rec.Argv, want)
	}
}

// NAS-035: NextFailNights. The counter grows on each attempted and unverified shutdown, raises
// AAM-NAS-06 exactly when it reaches ShutdownFailNightsBeforeMail (3), and resets on a verified
// shutdown. A skip leaves it unchanged.
func TestNAS035_NextFailNights(t *testing.T) {
	cases := []struct {
		name      string
		prev      int
		res       FinishResult
		wantNext  int
		wantRaise bool
	}{
		{name: "verified resets", prev: 0, res: FinishResult{Attempted: true, Verified: true}, wantNext: 0},
		{name: "fail from 0", prev: 0, res: FinishResult{Attempted: true}, wantNext: 1},
		{name: "fail from 1", prev: 1, res: FinishResult{Attempted: true}, wantNext: 2},
		{name: "fail reaches the mail threshold", prev: 2, res: FinishResult{Attempted: true}, wantNext: 3, wantRaise: true},
		{name: "fail past the threshold does not mail again", prev: 3, res: FinishResult{Attempted: true}, wantNext: 4},
		{name: "verified from 5 resets", prev: 5, res: FinishResult{Attempted: true, Verified: true}, wantNext: 0},
		{name: "skip keeps the counter", prev: 2, res: FinishResult{Skipped: "shutdown_off"}, wantNext: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			next, raise := NextFailNights(tc.prev, tc.res)
			if next != tc.wantNext || raise != tc.wantRaise {
				t.Errorf("NextFailNights(%d, %+v) = (%d, %v), want (%d, %v)",
					tc.prev, tc.res, next, raise, tc.wantNext, tc.wantRaise)
			}
		})
	}
}

// NAS-044: the nas_woken_by_us flag is trusted for 36 h. Older than that, in the future by
// more than 5 min, or unparsable, the shutdown is skipped as woken_flag_expired.
func TestNAS044_WokenFlagExpiry(t *testing.T) {
	cases := []struct {
		name string
		flag string
		runs bool
	}{
		{name: "35 h old: shutdown runs", flag: shutFlagAt(nasTestStart.Add(-35 * time.Hour)), runs: true},
		{name: "37 h old: expired", flag: shutFlagAt(nasTestStart.Add(-37 * time.Hour)), runs: false},
		{name: "unparsable: expired", flag: "not-a-time", runs: false},
		{name: "10 min in the future: expired", flag: shutFlagAt(nasTestStart.Add(10 * time.Minute)), runs: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sr := newShutRig(t, nil)
			sr.settings.values[nasTestFlagKey] = tc.flag
			sr.script445("F")
			res, _ := sr.smb.Finish(context.Background(), sr.input())
			if tc.runs {
				if !res.Attempted || len(sr.tools) != 1 {
					t.Errorf("Attempted = %v, RunTool calls = %d; want the shutdown to run", res.Attempted, len(sr.tools))
				}
				return
			}
			if res.Skipped != "woken_flag_expired" {
				t.Errorf("Skipped = %q, want woken_flag_expired", res.Skipped)
			}
			if len(sr.tools) != 0 {
				t.Errorf("RunTool calls = %+v, want none", sr.tools)
			}
		})
	}
}

// Safety guard (spec 12 s6.9 step 5): when the NAS host is this machine, by name, loopback or
// an address of this machine, Finish refuses and never runs shutdown.exe. A shutdown of this
// PC would power it off, so no case may reach RunTool.
func TestFinish_RefusesWhenNASHostIsThisMachine(t *testing.T) {
	paths := []string{
		`\\AAMBOX\b\Data`,
		`\\aambox.corp.local\b\Data`,
		`\\localhost\b\Data`,
		`\\127.0.0.5\b\Data`,
		`\\192.168.1.20\b\Data`,
	}
	for _, p := range paths {
		t.Run(p, func(t *testing.T) {
			sr := newShutRig(t, func(o *Options) { o.Path = p })
			sr.script445("F")
			res, err := sr.smb.Finish(context.Background(), sr.input())
			if res.Skipped != "host_is_local" {
				t.Errorf("Skipped = %q, want host_is_local", res.Skipped)
			}
			if res.Attempted || len(sr.tools) != 0 {
				t.Fatalf("shutdown was attempted on this machine: Attempted=%v RunTool=%+v", res.Attempted, sr.tools)
			}
			if err != nil {
				t.Errorf("error = %v, want nil for a refused (skipped) shutdown", err)
			}
		})
	}
}
