//go:build sim

package nasoff

import (
	"testing"
	"time"
)

func TestParseProductArgs(t *testing.T) {
	// The product's exact argv (internal/nas ShutdownArgs).
	p, err := Parse([]string{"/m", `\\192.0.2.10`, "/s", "/t", "60", "/f", "/c", "AAM Backup finished"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Host != "192.0.2.10" || !p.Shutdown || p.Delay != time.Minute || !p.Force || p.Comment != "AAM Backup finished" {
		t.Fatalf("%+v", p)
	}
	for _, bad := range [][]string{
		{"/s", "/t", "0"},           // no host: never this machine
		{"/m", `\\x`},               // neither /s nor /a
		{"/m", `\\x`, "/s", "/t"},   // missing value
		{"/m", `\\x`, "/s", "/r"},   // restart is not a NAS power-off
		{"/m", `\\x`, "/s", "junk"}, // stray argument
	} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestModeAndSignals(t *testing.T) {
	dir := t.TempDir()
	if m := ReadMode(dir); m.Mode != Accepted {
		t.Fatalf("default mode %+v", m)
	}
	_ = WriteMode(dir, Mode{Mode: Refused})
	if m := ReadMode(dir); m.Mode != Refused || m.Exit != DefaultRefusal {
		t.Fatalf("refused mode %+v", m)
	}
	c := Call{Real: time.Now(), Args: []string{"/m", `\\h`, "/s"}, Mode: Refused, Exit: 5, PID: 7}
	if err := Record(dir, c); err != nil {
		t.Fatal(err)
	}
	got, err := TakeSignals(dir)
	if err != nil || len(got) != 1 || got[0].Exit != 5 {
		t.Fatalf("signals %v %v", got, err)
	}
	if again, _ := TakeSignals(dir); len(again) != 0 {
		t.Fatal("signal not removed")
	}
	calls, _ := ReadCalls(dir)
	if len(calls) != 1 || calls[0].Args[1] != `\\h` {
		t.Fatalf("calls %+v", calls)
	}
}
