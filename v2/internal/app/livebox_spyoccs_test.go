//go:build livebox

package app

import (
	"testing"

	"aam/internal/livebox"
)

// TestLBSpyOccsWholeJudgesEveryNight: in the whole-drive lane GO-SPY-01 judges every nas backup occurrence. A night
// after a good night that did not wake the NAS is a missed wake and must be flagged, also after the switch day
// (the old wholeOccs dropped every wake-0 occurrence after lbWholeSwitchDay, so this was NOT_RUN).
func TestLBSpyOccsWholeJudgesEveryNight(t *testing.T) {
	l := &lbLane{conf: lbConf{Mode: "whole_drive"}, dayIdx: lbWholeSwitchDay + 1}
	l.nasOccs = []livebox.NASOccurrence{{Job: livebox.JobBackup, Target: "nas", Day: "2026-04-06",
		PassStatuses: []string{"SUCCESS"}, ShutdownAfterBackup: true, WakeCalls: 0, ShutdownCalls: 0}}
	c := l.spyCheck01()
	if c.Verdict != livebox.Fail {
		t.Fatalf("night after a good night with wake 0: verdict %s (%s), want FAIL", c.Verdict, c.Observed)
	}
	// After a non-good night with the NAS found awake: wake 0 and shutdown 0 pass, a shutdown fails.
	l.nasOccs[0].AfterNotGood, l.nasOccs[0].FoundAwake = true, true
	if c := l.spyCheck01(); c.Verdict != livebox.Pass {
		t.Fatalf("awake after a blocked night, no calls: verdict %s (%s), want PASS", c.Verdict, c.Observed)
	}
	l.nasOccs[0].ShutdownCalls = 1
	if c := l.spyCheck01(); c.Verdict != livebox.Fail {
		t.Fatalf("awake after a blocked night, shutdown 1: verdict %s (%s), want FAIL", c.Verdict, c.Observed)
	}
}
