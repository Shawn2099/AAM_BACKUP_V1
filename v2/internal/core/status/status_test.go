package status_test

import (
	"reflect"
	"testing"
	"time"

	"aam/internal/core/status"
)

// TestSTA001_AllOrder verifies All() returns the 15 statuses in canonical order.
func TestSTA001_AllOrder(t *testing.T) {
	want := []status.Status{
		status.Queued,
		status.Running,
		status.Success,
		status.SkippedFiles,
		status.Partial,
		status.Blocked,
		status.Failed,
		status.CheckFailed,
		status.Missed,
		status.Abandoned,
		status.Retired,
		status.Verified,
		status.PendingBackup,
		status.AuditIncomplete,
		status.AuditFailed,
	}
	got := status.All()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("All() = %v, want %v", got, want)
	}
}

// TestSTA002_ParseRoundTrip verifies Parse returns (s, true) for every known status.
func TestSTA002_ParseRoundTrip(t *testing.T) {
	for _, s := range status.All() {
		got, ok := status.Parse(string(s))
		if !ok || got != s {
			t.Errorf("Parse(%q) = (%q, %v), want (%q, true)", s, got, ok, s)
		}
	}
}

// TestSTA003_ParseExactCaseSensitive verifies unknown/mismatched strings return (raw, false).
func TestSTA003_ParseExactCaseSensitive(t *testing.T) {
	for _, raw := range []string{"success", " SUCCESS", "SUCCESS ", "CLOUD_SUCCESS", ""} {
		got, ok := status.Parse(raw)
		if ok || string(got) != raw {
			t.Errorf("Parse(%q) = (%q, %v), want (%q, false)", raw, got, ok, raw)
		}
	}
}

// TestSTA004_IsTerminal verifies only QUEUED and RUNNING are non-terminal.
func TestSTA004_IsTerminal(t *testing.T) {
	for _, s := range append(status.All(), status.Status("FOO")) {
		want := s != status.Queued && s != status.Running
		if got := status.IsTerminal(s); got != want {
			t.Errorf("IsTerminal(%q) = %v, want %v", s, got, want)
		}
	}
}

// TestSTA005_Category verifies Category mapping for all statuses plus unknown.
func TestSTA005_Category(t *testing.T) {
	want := map[status.Status]status.Cat{
		status.Queued:          status.CatRunning,
		status.Running:         status.CatRunning,
		status.Success:         status.CatOK,
		status.Verified:        status.CatOK,
		status.PendingBackup:   status.CatOK,
		status.SkippedFiles:    status.CatAttention,
		status.Partial:         status.CatAttention,
		status.AuditIncomplete: status.CatAttention,
		status.Blocked:         status.CatAction,
		status.Failed:          status.CatAction,
		status.CheckFailed:     status.CatAction,
		status.Missed:          status.CatAction,
		status.Abandoned:       status.CatAction,
		status.AuditFailed:     status.CatAction,
		status.Retired:         status.CatIdle,
		status.Status("FOO"):   status.CatAction,
	}
	for s, w := range want {
		if got := status.Category(s); got != w {
			t.Errorf("Category(%q) = %q, want %q", s, got, w)
		}
	}
}

// TestSTA006_IsGoodExhaustive verifies only 2 of 105 (status, job) cells are good.
func TestSTA006_IsGoodExhaustive(t *testing.T) {
	jobs := []string{"backup", "weekly_audit", "weekly_report", "monthly_report", "maintenance", "", "x"}
	goodCount := 0
	for _, s := range status.All() {
		for _, job := range jobs {
			got := status.IsGood(job, s)
			want := job == "backup" && (s == status.Success || s == status.SkippedFiles)
			if got != want {
				t.Errorf("IsGood(%q, %q) = %v, want %v", job, s, got, want)
			}
			if got {
				goodCount++
			}
		}
	}
	if goodCount != 2 {
		t.Fatalf("total good cells = %d, want 2", goodCount)
	}
}

// TestSTA007_GoodStatusesMatchesIsGood verifies GoodStatuses() equals {s : IsGood("backup", s)}.
func TestSTA007_GoodStatusesMatchesIsGood(t *testing.T) {
	gs := status.GoodStatuses()
	gotSet := make(map[status.Status]bool, len(gs))
	for _, s := range gs {
		gotSet[s] = true
	}
	for _, s := range status.All() {
		if gotSet[s] != status.IsGood("backup", s) {
			t.Errorf("GoodStatuses mismatch for %q: in slice=%v, IsGood=%v", s, gotSet[s], status.IsGood("backup", s))
		}
	}
}

// TestSTA008_AllowedExhaustive verifies Allowed(job, s) against spec 03 s6.3.
func TestSTA008_AllowedExhaustive(t *testing.T) {
	jobs := []string{"backup", "weekly_audit", "weekly_report", "monthly_report", "maintenance", "unknown_job"}
	all := append(status.All(), status.Status("UNKNOWN"))

	oracle := func(job string, s status.Status) bool {
		switch job {
		case "backup":
			switch s {
			case status.Queued, status.Running, status.Failed, status.Abandoned,
				status.Success, status.SkippedFiles, status.Partial,
				status.Blocked, status.CheckFailed, status.Retired, status.Missed:
				return true
			}
		case "weekly_audit":
			switch s {
			case status.Queued, status.Running, status.Failed, status.Abandoned,
				status.Missed, status.Verified, status.PendingBackup,
				status.AuditIncomplete, status.AuditFailed,
				status.Success: // Success: a check that compared nothing (R4), reason nothing_to_compare
				return true
			}
		case "weekly_report", "monthly_report", "maintenance":
			switch s {
			case status.Queued, status.Running, status.Failed, status.Abandoned, status.Success:
				return true
			}
		}
		return false
	}

	for _, job := range jobs {
		for _, s := range all {
			if got, want := status.Allowed(job, s), oracle(job, s); got != want {
				t.Errorf("Allowed(%q, %q) = %v, want %v", job, s, got, want)
			}
		}
	}
}

// TestSTA009_ReasonAllowedExhaustive verifies ReasonAllowed(s, reason) against spec 03 s6.4.
func TestSTA009_ReasonAllowedExhaustive(t *testing.T) {
	reasons := []string{
		"", "no_changes", "nothing_to_do", "time_limit", "first_upload", "errors",
		"fault", "unproven", "g1", "target", "backstop", "g3",
		"gap", "budget", "superseded", "crash", "stop", "upgrade",
		"accepted", "folder_retired", "differences", "could_not_check", "clock_ahead", "dest_off", "not_installed", "x",
	}
	allowedMap := map[status.Status]map[string]bool{
		status.Success:     {"": true, "no_changes": true, "nothing_to_do": true, "nothing_to_compare": true, "not_installed": true},
		status.Partial:     {"time_limit": true, "first_upload": true, "errors": true},
		status.Failed:      {"fault": true, "unproven": true},
		status.Blocked:     {"g1": true, "target": true},
		status.Missed:      {"gap": true, "budget": true, "superseded": true, "clock_ahead": true, "dest_off": true},
		status.Abandoned:   {"crash": true, "stop": true, "upgrade": true, "clock_ahead": true},
		status.Retired:     {"accepted": true, "folder_retired": true},
		status.CheckFailed: {"differences": true, "could_not_check": true},
	}

	for _, s := range append(status.All(), status.Status("UNKNOWN")) {
		for _, r := range reasons {
			want := false
			if _, known := status.Parse(string(s)); known {
				if set, ok := allowedMap[s]; ok {
					want = set[r]
				} else {
					want = (r == "")
				}
			}
			if got := status.ReasonAllowed(s, r); got != want {
				t.Errorf("ReasonAllowed(%q, %q) = %v, want %v", s, r, got, want)
			}
		}
	}
}

// TestSTA010_LabelTable verifies Label for every row of spec 03 s6.5.
func TestSTA010_LabelTable(t *testing.T) {
	cases := []struct {
		s      status.Status
		reason string
		want   string
	}{
		{status.Queued, "", "Waiting"},
		{status.Running, "", "Running now"},
		{status.Success, "", "Completed"},
		{status.Success, "no_changes", "No changes"},
		{status.Success, "nothing_to_do", "Nothing to back up yet"},
		{status.Success, "not_installed", "No report. This period ended before AAM Backup was installed"},
		{status.Success, "unexpected", "Completed"},
		{status.Partial, "time_limit", "Not complete (time limit)"},
		{status.Partial, "first_upload", "Not complete (first backup)"},
		{status.Partial, "errors", "Not complete (AAM Backup could not copy some files)"},
		{status.Partial, "other", "Not complete"},
		{status.Blocked, "g1", "Stopped to protect your files"},
		{status.Failed, "fault", "Failed"},
		{status.CheckFailed, "differences", "Copied. The daily check found a problem"},
		{status.Missed, "gap", "Did not run"},
		{status.Missed, "dest_off", "Did not run (destination turned off)"},
		{status.Abandoned, "crash", "Not complete (stopped before the end)"},
		{status.Retired, "accepted", "FY folder closed, backup kept"},
		{status.Verified, "", "Passed"},
		{status.PendingBackup, "", "Passed. Newer files wait for the next backup"},
		{status.AuditIncomplete, "", "Weekly check did not finish"},
		{status.AuditFailed, "", "Weekly check found differences"},
	}
	for _, tc := range cases {
		if got := status.Label(tc.s, tc.reason, 0); got != tc.want {
			t.Errorf("Label(%q, %q, 0) = %q, want %q", tc.s, tc.reason, got, tc.want)
		}
	}
}

// TestSTA011_SkippedFilesPlural verifies SKIPPED_FILES pluralization boundaries.
func TestSTA011_SkippedFilesPlural(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{-1, "Completed. AAM Backup skipped some files"},
		{0, "Completed. AAM Backup skipped some files"},
		{1, "Completed. AAM Backup skipped 1 file"},
		{2, "Completed. AAM Backup skipped 2 files"},
		{200, "Completed. AAM Backup skipped 200 files"},
		{1234, "Completed. AAM Backup skipped 1234 files"},
	}
	for _, tc := range cases {
		if got := status.Label(status.SkippedFiles, "", tc.n); got != tc.want {
			t.Errorf("Label(SKIPPED_FILES, %d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

// TestSTA012_LabelUnknown verifies unknown and empty status labels.
func TestSTA012_LabelUnknown(t *testing.T) {
	if got := status.Label(status.Status("FOO"), "", 0); got != "FOO" {
		t.Errorf("Label(FOO) = %q, want FOO", got)
	}
	if got := status.Label(status.Status(""), "", 0); got != "Unknown" {
		t.Errorf("Label(\"\") = %q, want Unknown", got)
	}
}

// TestSTA013_IsCatchup verifies the strict > 5 minute CatchupThreshold boundary.
func TestSTA013_IsCatchup(t *testing.T) {
	sched := time.Date(2027, 4, 1, 18, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		trigger string
		start   time.Time
		want    bool
	}{
		{"4m59s", "scheduled", sched.Add(4*time.Minute + 59*time.Second), false},
		{"5m00s", "scheduled", sched.Add(5 * time.Minute), false},
		{"5m01s", "scheduled", sched.Add(5*time.Minute + time.Second), true},
		{"manual+1h", "manual", sched.Add(time.Hour), false},
		{"retry+1h", "retry", sched.Add(time.Hour), false},
		{"zero", "scheduled", time.Time{}, false},
	}
	for _, tc := range cases {
		if got := status.IsCatchup(tc.trigger, sched, tc.start); got != tc.want {
			t.Errorf("STA-013 %s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestSTA014_TriggerLabel verifies every row of s6.6.
func TestSTA014_TriggerLabel(t *testing.T) {
	cases := []struct {
		trigger, reason string
		catchup         bool
		want            string
	}{
		{"scheduled", "", false, "Scheduled"},
		{"scheduled", "anything", true, "Scheduled (late)"},
		{"manual", "", false, "Manual"},
		{"manual", "", true, "Manual"},
		{"retry", "transport", false, "Retry after a network error"},
		{"retry", "after_crash", false, "Try again after a stop"},
		{"retry", "upgrade", false, "Try again after an upgrade"},
		{"retry", "first_upload", false, "First upload continues"},
		{"retry", "mail", false, "Try again after the report email failed"},
		{"retry", "other", false, "Try again"},
		{"custom", "", false, "custom"},
	}
	for _, tc := range cases {
		if got := status.TriggerLabel(tc.trigger, tc.reason, tc.catchup); got != tc.want {
			t.Errorf("STA-014 TriggerLabel(%q, %q, %v) = %q, want %q", tc.trigger, tc.reason, tc.catchup, got, tc.want)
		}
	}
}

// TestRetiresYearOnlySuccess: a financial year retires only on a SUCCESS backup pass (ARCHITECTURE s13,
// R5). SKIPPED_FILES is good but never final; every other job and status is not.
func TestRetiresYearOnlySuccess(t *testing.T) {
	for _, s := range status.All() {
		for _, job := range []string{"backup", "weekly_audit", "maintenance", ""} {
			want := job == "backup" && s == status.Success
			if got := status.RetiresYear(job, s); got != want {
				t.Errorf("RetiresYear(%q, %q) = %v, want %v", job, s, got, want)
			}
		}
	}
	if status.RetiresYear("backup", status.SkippedFiles) {
		t.Error("SKIPPED_FILES must not retire a year")
	}
}
