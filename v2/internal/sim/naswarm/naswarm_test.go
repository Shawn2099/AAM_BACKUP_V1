//go:build sim

package naswarm

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	local  = `\\127.0.0.1\aam_sim_x_nas`
	remote = `\\192.0.2.60\aam_sim_x_nas`
)

// fakeConn fails the address form for the first failRemote attempts (Win32 86), and records every call.
type fakeConn struct {
	failRemote int
	failLocal  bool
	remoteN    int
	calls      []string
	connected  map[string]bool
}

func (f *fakeConn) Connect(unc string) error {
	f.calls = append(f.calls, "connect "+unc)
	if unc == local && f.failLocal {
		return errors.New("Win32 53")
	}
	if unc == remote {
		f.remoteN++
		if f.remoteN <= f.failRemote {
			return errors.New("Win32 86")
		}
	}
	if f.connected == nil {
		f.connected = map[string]bool{}
	}
	f.connected[unc] = true
	return nil
}

func (f *fakeConn) Disconnect(unc string) error {
	f.calls = append(f.calls, "disconnect "+unc)
	delete(f.connected, unc)
	return nil
}

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time        { return c.t }
func (c *fakeClock) sleep(d time.Duration) { c.t = c.t.Add(d) }
func opts(c *fakeClock, limit time.Duration) Options {
	return Options{Local: local, Remote: remote, Limit: limit, Every: 5 * time.Second, Now: c.now, Sleep: c.sleep}
}

// NWU-001: local name first, then the address; both disconnected; nothing left connected.
func TestWarmOrderFirstTry(t *testing.T) {
	c := &fakeClock{t: time.Unix(0, 0)}
	f := &fakeConn{}
	r := Warm(f, opts(c, 5*time.Minute))
	want := []string{"connect " + local, "connect " + remote, "disconnect " + remote, "disconnect " + local}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls = %v, want %v", f.calls, want)
	}
	if !r.OK || !r.FirstTry || r.Tries != 1 || r.Took != 0 || r.LocalErr != "" {
		t.Fatalf("result = %+v", r)
	}
	if len(f.connected) != 0 {
		t.Fatalf("left connected: %v", f.connected)
	}
}

// NWU-002: the address fails with 86 a few times, then works; the retries are Every apart.
func TestWarmRetriesUntilAddressWorks(t *testing.T) {
	c := &fakeClock{t: time.Unix(0, 0)}
	f := &fakeConn{failRemote: 3}
	r := Warm(f, opts(c, 5*time.Minute))
	if !r.OK || r.FirstTry || r.Tries != 4 || r.Took != 15*time.Second {
		t.Fatalf("result = %+v", r)
	}
	if f.calls[0] != "connect "+local || f.calls[len(f.calls)-1] != "disconnect "+local {
		t.Fatalf("local connect must be first and its disconnect last: %v", f.calls)
	}
	if len(f.connected) != 0 {
		t.Fatalf("left connected: %v", f.connected)
	}
	if !strings.Contains(r.Summary(), "warm-up ok in 15s") {
		t.Fatalf("summary %q", r.Summary())
	}
}

// NWU-003: the address never works: the retry is bounded by Limit, the local connection is still dropped,
// and the result names the last error.
func TestWarmBoundedByLimit(t *testing.T) {
	c := &fakeClock{t: time.Unix(0, 0)}
	f := &fakeConn{failRemote: 1 << 30}
	r := Warm(f, opts(c, time.Minute))
	if r.OK || r.Err != "Win32 86" {
		t.Fatalf("result = %+v", r)
	}
	if r.Took > time.Minute || r.Tries < 10 || r.Tries > 13 {
		t.Fatalf("took %v in %d tries, want within the 1 min limit at 5 s gaps", r.Took, r.Tries)
	}
	if len(f.connected) != 0 {
		t.Fatalf("left connected: %v", f.connected)
	}
	if !strings.Contains(r.Summary(), "FAILED") {
		t.Fatalf("summary %q", r.Summary())
	}
}

// NWU-004: a failed local-name connect does not stop the address attempts and is not disconnected.
func TestWarmLocalFailureStillTriesAddress(t *testing.T) {
	c := &fakeClock{t: time.Unix(0, 0)}
	f := &fakeConn{failLocal: true}
	r := Warm(f, opts(c, time.Minute))
	if !r.OK || r.LocalErr != "Win32 53" {
		t.Fatalf("result = %+v", r)
	}
	for _, x := range f.calls {
		if x == "disconnect "+local {
			t.Fatalf("disconnected a local connection that never existed: %v", f.calls)
		}
	}
}

// NWU-005: power-on order: share, address, warm-up, then open (reported on) — and open only after the warm-up.
func TestPowerOnOrder(t *testing.T) {
	var seq []string
	s := Steps{
		ShareUp: func() error { seq = append(seq, "share"); return nil },
		IPUp:    func() error { seq = append(seq, "ip"); return nil },
		Warm:    func() Result { seq = append(seq, "warm"); return Result{OK: true} },
		Open:    func(r Result) { seq = append(seq, "open") },
	}
	if _, err := PowerOn(s); err != nil {
		t.Fatal(err)
	}
	if want := []string{"share", "ip", "warm", "open"}; !reflect.DeepEqual(seq, want) {
		t.Fatalf("order %v, want %v", seq, want)
	}
}

// NWU-006: a failed warm-up still opens (the NAS is up; the caller reports a lab fault); a failed share or
// address step opens nothing.
func TestPowerOnFailures(t *testing.T) {
	opened := false
	s := Steps{
		ShareUp: func() error { return nil },
		IPUp:    func() error { return nil },
		Warm:    func() Result { return Result{OK: false, Err: "Win32 86"} },
		Open:    func(Result) { opened = true },
	}
	r, err := PowerOn(s)
	if err != nil || !opened || r.OK {
		t.Fatalf("failed warm-up: err %v opened %v r %+v", err, opened, r)
	}
	for _, bad := range []string{"share", "ip"} {
		opened, warmed := false, false
		s := Steps{
			ShareUp: func() error {
				if bad == "share" {
					return errors.New("x")
				}
				return nil
			},
			IPUp: func() error {
				if bad == "ip" {
					return errors.New("x")
				}
				return nil
			},
			Warm: func() Result { warmed = true; return Result{OK: true} },
			Open: func(Result) { opened = true },
		}
		if _, err := PowerOn(s); !errors.Is(err, ErrStep) || opened || warmed {
			t.Fatalf("%s failure: err %v opened %v warmed %v", bad, err, opened, warmed)
		}
	}
}
