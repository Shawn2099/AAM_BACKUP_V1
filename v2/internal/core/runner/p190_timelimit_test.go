package runner_test

import (
	"context"
	"testing"
	"time"

	"aam/internal/core/faults"
)

// P190 through the real runner, store and notify: rclone exit 10 (time limit) ends the pass PARTIAL time_limit.
// Nights 1 and 2 raise nothing; night 3 in a row opens AAM-RUN-01, mailed once; night 4 sends nothing more; a
// clean night closes it.
func TestPipeP190_TimeLimitMailedOnThirdNight(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true})
	open := func() int {
		inc, err := g.env.DB.OpenIncidents(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return len(inc)
	}
	// A good first night, so the later nights are not first-upload nights.
	g.tool.on("transfer", pStep{log: []map[string]any{lnCopied("a.txt"), lnStats(1, 0, 0)}})
	first := g.nightOccurrence("cloud", bdT0.Add(-24*time.Hour))
	g.run(context.Background(), first[0])
	g.wantStatus(first[0].ID, "SUCCESS", "*", "")
	for i := 0; i < 4; i++ {
		g.env.Clock.Advance(24 * time.Hour)
		g.tool.on("transfer", pStep{exit: 10, log: []map[string]any{lnCopied("a.txt"), lnStats(1, 0, 0)}})
		rows := g.nightOccurrence("cloud", bdT0.Add(time.Duration(i)*24*time.Hour))
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "PARTIAL", "time_limit", "AAM-RUN-01")
		if want := map[int]int{0: 0, 1: 0, 2: 1, 3: 1}[i]; open() != want {
			t.Fatalf("night %d: open incidents = %d, want %d", i+1, open(), want)
		}
	}
	inc, _ := g.env.DB.OpenIncidents(context.Background(), nil)
	if inc[0].FaultCode != faults.CodeRUN01 || inc[0].Sends != 1 || inc[0].FirstMailedAt == nil {
		t.Fatalf("incident = %+v, want AAM-RUN-01 mailed once", inc[0])
	}

	g.env.Clock.Advance(24 * time.Hour)
	g.tool.on("transfer", pStep{log: []map[string]any{lnStats(0, 0, 0)}})
	next := g.nightOccurrence("cloud", bdT0.Add(4*24*time.Hour))
	g.run(context.Background(), next[0])
	g.wantStatus(next[0].ID, "SUCCESS", "*", "")
	if open() != 0 {
		t.Fatal("incident still open after a good night")
	}
}
