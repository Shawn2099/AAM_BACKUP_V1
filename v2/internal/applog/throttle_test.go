package applog

import (
	"testing"
	"time"
)

func TestThrottleLogsFirstThenHourlyThenRecovery(t *testing.T) {
	var th Throttle
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	if ok, _ := th.Failed("hb", "disk full", t0); !ok {
		t.Fatal("first failure must be logged")
	}
	for i := 1; i <= 59; i++ {
		if ok, _ := th.Failed("hb", "disk full", t0.Add(time.Duration(i)*time.Minute)); ok {
			t.Fatalf("repeat %d logged inside the hour", i)
		}
	}
	ok, rep := th.Failed("hb", "disk full", t0.Add(time.Hour))
	if !ok || rep != 59 {
		t.Fatalf("hourly line: ok=%v repeats=%d, want true 59", ok, rep)
	}
	if ok, _ := th.Failed("hb", "other error", t0.Add(61*time.Minute)); !ok {
		t.Fatal("a changed error text must be logged at once")
	}
	if !th.OK("hb") {
		t.Fatal("recovery must be reported once")
	}
	if th.OK("hb") {
		t.Fatal("recovery must be reported only once")
	}
}
