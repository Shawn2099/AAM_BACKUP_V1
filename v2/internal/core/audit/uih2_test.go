package audit

// UI-H2 (UI flow findings 2026-12-04): the audit wrote "killed":"" on every row; the run page decoded killed as a
// bool and showed "details unreadable" for every weekly_audit run. killed is the kill reason string of 03 s3.6,
// written only when the check was killed, as the runner writes it.

import (
	"testing"
	"time"
)

func TestUIH2_AuditDetailKilledOnlyWhenKilled(t *testing.T) {
	fx := newFixture(t, fixtureOpt{})
	row := fx.addAuditRow("nas", auditFY, 1, fx.deadline(6*time.Hour))
	fx.checkRule(row, 1, "= a.txt\n+ new.txt\n")
	fx.mustRun(row)

	final := fx.finalOf(row.ID)
	if final.Status != "AUDIT_FAILED" {
		t.Fatalf("status = %s, want AUDIT_FAILED", final.Status)
	}
	if v, ok := final.Detail["killed"]; ok {
		t.Errorf("detail.killed = %#v on a check that was not killed, want no key", v)
	}
	a := section(t, final.Detail, "audit")
	if a["differences"] != float64(1) {
		t.Errorf("detail.audit.differences = %v, want 1", a["differences"])
	}
}
