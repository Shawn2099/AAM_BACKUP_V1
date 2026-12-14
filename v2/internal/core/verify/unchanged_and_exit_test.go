package verify

import (
	"testing"
	"time"
)

// A '*' file that has not changed since the last good backup is a real difference.
func TestDecideAuditUnchangedFileDifferenceFails(t *testing.T) {
	ref := auditStart
	v := DecideAudit(AuditInput{
		Exit: 1, DiffParsed: true, RefStart: &ref, Now: ref.Add(48 * time.Hour),
		Entries:     []Entry{{Sym: '*', Path: "a.txt"}},
		SourceTimes: map[string]TimeInfo{NormPath("a.txt"): {Known: true, T: ref.Add(-time.Hour)}},
	})
	if v.Status != auditFailed {
		t.Fatalf("%+v, want AUDIT_FAILED", v)
	}
}

// Any exit other than 0 or 1 means the check did not finish, even with a readable diff.
func TestDecideDailyUnexpectedExit(t *testing.T) {
	v := DecideDaily(DailyInput{Exit: 2, DiffParsed: true, Entries: []Entry{{Sym: '*', Path: "a.txt"}},
		Locked: map[string]bool{NormPath("a.txt"): true}})
	if v.Pass || v.Reason != "could_not_check" {
		t.Fatalf("%+v, want could_not_check", v)
	}
}
