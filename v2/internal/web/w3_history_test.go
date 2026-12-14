package web

// W3: Backup History (columns, weekly check line, Problems Only, the 200 line).

import (
	"strings"
	"testing"
	"time"

	"aam/internal/core/status"
)

func TestW3HistoryColumnsAndFilter(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	at := srvNow.Add(-5 * time.Hour)
	hstAddRun(t, e.env, hstRun{Target: "cloud", Status: string(status.Success), Started: at})
	hstAddRun(t, e.env, hstRun{Target: "nas", Status: string(status.Failed), Reason: "fault", Started: at.Add(time.Minute), Fault: "AAM-DST-01"})
	hstAddRun(t, e.env, hstRun{Job: "weekly_audit", Target: "nas", Status: string(status.Verified), Started: at.Add(2 * time.Minute)})
	body := hstGet(t, e, "/runs").Body.String()
	for _, want := range []string{">Date And Time<", ">Destination<", ">FY Folder<", ">Result<", "Weekly Check", "Problems Only", "Press a date to see the details."} {
		if !strings.Contains(body, want) {
			t.Errorf("history lacks %q", want)
		}
	}
	for _, gone := range []string{">Kind<", ">Problem<", "Last Updated", "maximum of", ", Backup "} {
		if strings.Contains(body, gone) {
			t.Errorf("history still has %q", gone)
		}
	}
	if strings.Contains(body, "newest 200") {
		t.Error("the 200 line shows although the list is not full")
	}
	only := hstGet(t, e, "/runs?only=problems").Body.String()
	if !strings.Contains(only, "Failed") || strings.Contains(only, ">Safe<") || strings.Contains(only, "Weekly Check</span>") {
		t.Errorf("Problems Only must keep the failed backup and drop the good rows:\n%s", only)
	}
	if !strings.Contains(only, `aria-current="true">Problems Only`) {
		t.Error("Problems Only is not marked as the current filter")
	}
}

func TestW3HistoryFullListLine(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", true)
	e := hstEnv(t, cfg, srvNow.Add(-48*time.Hour))
	at := srvNow.Add(-5 * time.Hour)
	for i := 0; i < RunsListLimit; i++ {
		hstAddRun(t, e.env, hstRun{Target: "cloud", Status: string(status.Success), Started: at.Add(time.Duration(i) * time.Second)})
	}
	if body := hstGet(t, e, "/runs").Body.String(); !strings.Contains(body, "Only the newest 200 backups are shown.") {
		t.Error("a full list must say that it is cut")
	}
}
