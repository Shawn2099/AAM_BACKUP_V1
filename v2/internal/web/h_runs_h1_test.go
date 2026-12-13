package web

// 2.1.1 H1/H2: the result words of docs/ui/SCENARIOS.md s2, and the fact cards read from the detail the runner
// really writes (verify.DailyVerdict has no JSON names of its own).

import (
	"encoding/json"
	"testing"

	"aam/internal/core/status"
	"aam/internal/core/verify"
	"aam/internal/store"
)

func TestH1_ResultWords(t *testing.T) {
	want := map[status.Status]resultChip{
		status.Success:         {"Safe", "ok"},
		status.Verified:        {"Safe", "ok"},
		status.SkippedFiles:    {"Some Files Skipped", "warn"},
		status.Partial:         {"Not Complete", "warn"},
		status.AuditIncomplete: {"Check Did Not Finish", "warn"},
		status.CheckFailed:     {"Check Found Differences", "warn"},
		status.AuditFailed:     {"Check Found Differences", "warn"},
		status.Blocked:         {"Stopped To Protect Your Files", "bad"},
		status.Failed:          {"Failed", "bad"},
		status.Abandoned:       {"Not Complete", "bad"},
		status.Missed:          {"Did Not Run", "bad"},
		status.Queued:          {"Waiting", "idle"},
		status.PendingBackup:   {"Passed, Waiting For Backup", "idle"},
		status.Running:         {"Running Now", "run"},
		status.Retired:         {"Closed, Backup Kept", "idle"},
	}
	for _, st := range status.All() {
		if got := resultOf(store.Run{Job: "backup", Status: string(st)}, "Label"); got != want[st] {
			t.Errorf("%s: %+v, want %+v", st, got, want[st])
		}
	}
	// A good row that did not copy or compare anything keeps its own label.
	reason := "nothing_to_do"
	for _, r := range []store.Run{
		{Job: "backup", Status: string(status.Success), StatusReason: &reason},
		{Job: "weekly_report", Status: string(status.Success)},
	} {
		if got := resultOf(r, "Label"); got.Word != "Label" {
			t.Errorf("%s: word %q, want the status label", r.Job, got.Word)
		}
	}
}

func TestH2_DailyCheckAndSnapshotFromRunnerDetail(t *testing.T) {
	for _, c := range []struct {
		v    verify.DailyVerdict
		want string
	}{
		{verify.DailyVerdict{Pass: true}, "All files are the same."},
		{verify.DailyVerdict{Pass: true, DiffTotal: 2}, "The check passed."},
		{verify.DailyVerdict{Pass: true, Skipped: "nothing_copied"}, "No files to check."},
		{verify.DailyVerdict{Reason: "differences"}, "Some files are different."},
		{verify.DailyVerdict{Reason: "could_not_check"}, "AAM Backup could not check the files."},
	} {
		raw, err := json.Marshal(map[string]any{"verify": &c.v, "without_snapshot": true})
		if err != nil {
			t.Fatal(err)
		}
		dj, ok := parseRunJSON(string(raw))
		if !ok || !dj.WithoutSnapshot {
			t.Fatalf("detail %s: readable %v, without snapshot %v", raw, ok, dj.WithoutSnapshot)
		}
		if got := dailyCheckText(dj); got != c.want {
			t.Errorf("detail %s: %q, want %q", raw, got, c.want)
		}
	}
}
