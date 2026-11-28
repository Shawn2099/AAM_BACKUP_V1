package fakewin_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"aam/internal/testsupport/fakeclock"
	"aam/internal/testsupport/fakewin"
	"aam/internal/winsys"
)

var t0 = time.Date(2026, time.November, 28, 12, 0, 0, 0, time.UTC)

const share = `\\nas01\b`

// errnoOf returns the Win32 error code wrapped in err, if any (same shape winsys uses).
func errnoOf(err error) (uint32, bool) {
	var en syscall.Errno
	if errors.As(err, &en) {
		return uint32(en), true
	}
	return 0, false
}

// TSU-060: scripted WNet [1219, ok]; first Add 1219, second ok; Calls ordered with fake-clock times.
func TestTSU060_WNetScriptOrderAndClock(t *testing.T) {
	clk := fakeclock.New(t0)
	f := fakewin.New(t, clk)
	f.ScriptAdd(share, 1219, 0)

	err1 := f.Add(share, `NAS\aam`, "pw", true)
	if code, ok := errnoOf(err1); !ok || code != 1219 {
		t.Fatalf("first Add: want Win32 error 1219, got %v", err1)
	}
	clk.Advance(2 * time.Second)
	if err2 := f.Add(share, `NAS\aam`, "pw", true); err2 != nil {
		t.Fatalf("second Add: want nil, got %v", err2)
	}

	calls := f.Calls("WNet")
	if len(calls) != 2 {
		t.Fatalf("WNet calls: want 2, got %d (%+v)", len(calls), calls)
	}
	for i, c := range calls {
		if c.Name != "Add" {
			t.Fatalf("call %d: want Name Add, got %q", i, c.Name)
		}
		if len(c.Args) < 1 || c.Args[0] != share {
			t.Fatalf("call %d: want first arg %q, got %v", i, share, c.Args)
		}
	}
	if !calls[0].At.Equal(t0) {
		t.Fatalf("call 0 At: want %v, got %v", t0, calls[0].At)
	}
	if !calls[1].At.Equal(t0.Add(2 * time.Second)) {
		t.Fatalf("call 1 At: want fake-clock T+2s, got %v", calls[1].At)
	}
}

// TSU-061: no script, shutdown is refused (exit 5), never a success.
func TestTSU061_ShutdownDefaultRefused(t *testing.T) {
	f := fakewin.New(t, fakeclock.New(t0))
	res := f.RunSystemTool(context.Background(), "shutdown", []string{"/m", `\\nas01`, "/s", "/t", "60", "/f"}, time.Minute)
	if res.Exit != 5 {
		t.Fatalf("unscripted shutdown: want exit 5 (refused), got %d (SpawnErr=%v)", res.Exit, res.SpawnErr)
	}
	if res.SpawnErr != nil || res.TimedOut {
		t.Fatalf("unscripted shutdown: want a plain exit 5, got SpawnErr=%v TimedOut=%v", res.SpawnErr, res.TimedOut)
	}
	calls := f.Calls("Tool")
	if len(calls) != 1 || calls[0].Name != "shutdown" {
		t.Fatalf("Tool calls: want one shutdown record, got %+v", calls)
	}
}

// TSU-062: port 445 sequence [closed, closed, open]; the last value repeats after the queue ends.
func TestTSU062_PortSequenceRepeatsLast(t *testing.T) {
	f := fakewin.New(t, fakeclock.New(t0))
	const addr = "10.0.0.5:445"
	f.ScriptDial(addr, false, false, true)

	want := []bool{false, false, true, true, true}
	for i, wantOpen := range want {
		conn, err := f.Dial(context.Background(), "tcp", addr)
		if wantOpen {
			if err != nil || conn == nil {
				t.Fatalf("dial %d: want open, got conn=%v err=%v", i, conn, err)
			}
			_ = conn.Close()
		} else {
			if err == nil {
				t.Fatalf("dial %d: want closed (error), got open", i)
			}
			if conn != nil {
				t.Fatalf("dial %d: closed dial returned a connection", i)
			}
		}
	}

	calls := f.Calls("Ports")
	if len(calls) != len(want) {
		t.Fatalf("Ports calls: want %d, got %d", len(want), len(calls))
	}
	for i, c := range calls {
		if len(c.Args) < 2 || c.Args[1] != addr {
			t.Fatalf("Ports call %d: want addr %q in Args, got %v", i, addr, c.Args)
		}
	}
}

// WIN-013: WNet records remote, user and explicit flag; the password appears in no call and no error.
func TestWIN013_WNetRecordsExplicitNoPassword(t *testing.T) {
	const pw = "Pw!123-secret"
	f := fakewin.New(t, fakeclock.New(t0))
	f.ScriptAdd(share, 1219)

	err := f.Add(share, `NAS\aam`, pw, true)
	if err == nil || strings.Contains(err.Error(), pw) {
		t.Fatalf("Add with 1219: want error without the password, got %v", err)
	}
	if err2 := f.Add(share, "", "", false); err2 != nil {
		t.Fatalf("second Add (not explicit): want nil, got %v", err2)
	}
	if cerr := f.Cancel(share, true); cerr != nil {
		t.Fatalf("Cancel: want nil, got %v", cerr)
	}

	calls := f.Calls("WNet")
	if len(calls) != 3 {
		t.Fatalf("WNet calls: want 3, got %d", len(calls))
	}
	if got := strings.Join(calls[0].Args, "|"); !strings.Contains(got, share) || !strings.Contains(got, `NAS\aam`) || !strings.Contains(got, "true") {
		t.Fatalf("Add explicit: want remote, user and explicit=true recorded, got %q", got)
	}
	if got := strings.Join(calls[1].Args, "|"); !strings.Contains(got, "false") {
		t.Fatalf("Add not explicit: want explicit=false recorded, got %q", got)
	}
	for i, c := range calls {
		if strings.Contains(strings.Join(c.Args, "|"), pw) || strings.Contains(c.Name, pw) {
			t.Fatalf("call %d leaks the password: %+v", i, c)
		}
	}
}

// Documented default: unscripted WNet calls succeed.
func TestWNet_UnscriptedDefaultSucceeds(t *testing.T) {
	f := fakewin.New(t, fakeclock.New(t0))
	if err := f.Add(share, "", "", false); err != nil {
		t.Fatalf("unscripted Add: want nil, got %v", err)
	}
	if err := f.Cancel(share, false); err != nil {
		t.Fatalf("unscripted Cancel: want nil, got %v", err)
	}
}

// Documented default: an unscripted dial to port 445 is open (success), per the spec 29 s6.7 rule.
func TestPorts_UnscriptedDefaultOpen(t *testing.T) {
	f := fakewin.New(t, fakeclock.New(t0))
	conn, err := f.Dial(context.Background(), "tcp", "10.0.0.9:445")
	if err != nil || conn == nil {
		t.Fatalf("unscripted dial: want open, got conn=%v err=%v", conn, err)
	}
	_ = conn.Close()
}

// Scripted shutdown exit 0 once; afterwards the unscripted default (exit 5) applies again.
func TestTool_ScriptedShutdownThenDefault(t *testing.T) {
	f := fakewin.New(t, fakeclock.New(t0))
	f.ScriptTool("shutdown", winsys.ToolResult{Exit: 0})

	first := f.RunSystemTool(context.Background(), "shutdown", []string{"/a"}, time.Minute)
	second := f.RunSystemTool(context.Background(), "shutdown", []string{"/a"}, time.Minute)
	if first.Exit != 0 {
		t.Fatalf("first shutdown: want scripted exit 0, got %d", first.Exit)
	}
	if second.Exit != 5 {
		t.Fatalf("second shutdown: want default exit 5, got %d", second.Exit)
	}
}

// ARP lookup: a scripted ip returns its mac; an unknown ip is an error, never an invented mac.
func TestARP_SetAndLookup(t *testing.T) {
	f := fakewin.New(t, fakeclock.New(t0))
	f.SetARP("192.168.1.50", "00:11:22:aa:bb:cc")

	mac, err := f.SendARP(net.ParseIP("192.168.1.50"))
	if err != nil || mac != "00:11:22:aa:bb:cc" {
		t.Fatalf("SendARP known ip: want mac 00:11:22:aa:bb:cc, got %q err=%v", mac, err)
	}
	if _, err := f.SendARP(net.ParseIP("192.168.1.51")); err == nil {
		t.Fatal("SendARP unknown ip: want error, got nil")
	}
}

// Disk free: a scripted path returns its bytes; an unknown path is an error.
func TestDiskFree_SetAndRead(t *testing.T) {
	f := fakewin.New(t, fakeclock.New(t0))
	const five = int64(5) << 30
	f.SetDiskFree(`\\nas01\b\`, five)

	got, err := f.DiskFreeBytes(`\\nas01\b\`)
	if err != nil || got != five {
		t.Fatalf("DiskFreeBytes known path: want %d, got %d err=%v", five, got, err)
	}
	if _, err := f.DiskFreeBytes(`\\nas02\x\`); err == nil {
		t.Fatal("DiskFreeBytes unknown path: want error, got nil")
	}
}
