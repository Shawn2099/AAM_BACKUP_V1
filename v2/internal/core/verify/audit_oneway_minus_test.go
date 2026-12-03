package verify

import (
	"testing"
	"time"
)

// With one-way sync a '-' entry is a real difference even if its folder changed since the last backup.
func TestDecideAuditOneWayMinusIsNeverPending(t *testing.T) {
	ref := auditStart
	in := AuditInput{
		Exit: 1, DiffParsed: true, OneWay: true, RefStart: &ref, Now: ref.Add(48 * time.Hour),
		Entries:     []Entry{{Sym: '-', Path: "a/b.txt"}},
		SourceTimes: map[string]TimeInfo{NormPath("a/b.txt"): {Known: true, T: ref.Add(time.Hour)}},
	}
	if v := DecideAudit(in); v.Status != auditFailed || v.Pending != 0 {
		t.Fatalf("one-way: %+v, want AUDIT_FAILED with nothing pending", v)
	}
	in.OneWay = false
	if v := DecideAudit(in); v.Status != auditPending {
		t.Fatalf("two-way: %+v, want PENDING_BACKUP", v)
	}
}
