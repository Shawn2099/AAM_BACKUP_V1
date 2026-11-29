package report

import (
	"testing"
	"time"

	"aam/internal/core/status"
	"aam/internal/store"
)

// Tests for Model.Build (spec 16 s3, s6.2 to s6.5). Rows: RPT-006..014 as assigned to M6-C11
// (RPT-006 moved here from M6-C10). RPT-015..023 belong to M6-C12/C13 and RPT-016 (data protected
// arithmetic) is left for the decision log.
// Build is pure: every input is a plain value built here (no DB, no clock, no files).
// Build trusts its caller for period membership (run.go filters with RowsInPeriod and the
// notification query), so fixtures keep every row inside the period unless a test says otherwise.
// The COMPILE-ONLY STUB at the bottom of this file is deleted by the code writer (M6-C11-C), nothing else.

const modelTarget = "cloud"

// modelPeriod is the weekly period of the report Monday 2026-11-23: [Tue 11-17, Tue 11-24) IST.
func modelPeriod() Period {
	return Weekly(ist(2026, 11, 23, 8, 0))
}

// modelRun is a backup row of the cloud target. Trigger and status are the 03 s3.2 text values.
func modelRun(id int64, trigger, fy, st string, sched time.Time) store.Run {
	return store.Run{
		ID: id, Job: "backup", Target: modelTarget, FY: fy, Trigger: trigger,
		Status: st, ScheduledFor: sched, DetailJSON: "{}",
	}
}

// modelAudit is a weekly_audit row of the cloud target.
func modelAudit(id int64, st string, sched time.Time) store.Run {
	return store.Run{
		ID: id, Job: "weekly_audit", Target: modelTarget, Trigger: "scheduled",
		Status: st, ScheduledFor: sched, DetailJSON: "{}",
	}
}

// modelIncident is an open incident of the cloud target. kind is "ACTION" or "WARNING" (03 s7.3).
func modelIncident(kind, class, fault string, opened time.Time) store.Incident {
	return store.Incident{
		Key: class + "|" + fault, Class: class, Kind: kind, FaultCode: fault,
		Target: modelTarget, FY: "FY26-27", Job: "backup", OpenedAt: opened, DetailJSON: "{}",
	}
}

// modelMail is one alert notification created inside the period.
func modelMail(id int64, outcome string) store.Notification {
	return store.Notification{
		ID: id, Kind: "incident", Audience: "alerts", Outcome: outcome,
		CreatedAt: ist(2026, 11, 18, 18, 5),
	}
}

// modelRepeat returns n copies of outcome, for mail fixtures.
func modelRepeat(outcome string, n int) []string {
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, outcome)
	}
	return out
}

// modelHealthy is a PROTECTED week for one cloud target: one good scheduled night, a VERIFIED
// weekly audit, no incidents, one SENT mail. Each test changes one thing from it.
func modelHealthy() Input {
	night := modelRun(1, "scheduled", "FY26-27", "SUCCESS", ist(2026, 11, 18, 18, 0))
	audit := modelAudit(100, "VERIFIED", ist(2026, 11, 22, 6, 0))
	return Input{
		Kind:        KindWeekly,
		Period:      modelPeriod(),
		FirmName:    "Test Firm",
		GeneratedAt: ist(2026, 11, 23, 8, 0),
		AppVersion:  "test",
		Targets: []TargetInput{{
			Target:          modelTarget,
			BackupRows:      []store.Run{night},
			AuditRows:       []store.Run{audit},
			LastAudit:       &audit,
			NewestGoodPerFY: []store.Run{night},
			LastGood:        &night,
		}},
		Notifications: []store.Notification{modelMail(1, "SENT")},
	}
}

// modelNightsOf runs Build on the healthy week with the cloud backup rows replaced by rows,
// and returns the cloud summary.
func modelNightsOf(t *testing.T, rows ...store.Run) TargetSummary {
	t.Helper()
	in := modelHealthy()
	in.Targets[0].BackupRows = rows
	m := Build(in)
	if len(m.Targets) != 1 {
		t.Fatalf("Targets = %d, want 1", len(m.Targets))
	}
	return m.Targets[0]
}

func checkNights(t *testing.T, got TargetSummary, wantTotal, wantGood int) {
	t.Helper()
	if got.NightsTotal != wantTotal || got.NightsGood != wantGood {
		t.Errorf("nights good/total = %d/%d, want %d/%d", got.NightsGood, got.NightsTotal, wantGood, wantTotal)
	}
}

// RPT-006: a retry row that succeeds after a FAILED row of the same occurrence is one good night.
// The retry shares scheduled_for with the failed row, so both are the same night (16 s6.2 steps 1-2).
func TestRPT006_RetryGoodAfterFailedIsOneGoodNight(t *testing.T) {
	sched := ist(2026, 11, 18, 18, 0)
	failed := modelRun(1, "scheduled", "FY26-27", "FAILED", sched)
	retry := modelRun(2, "retry", "FY26-27", "SUCCESS", sched)

	t.Run("FAILED alone is one night, not good", func(t *testing.T) {
		checkNights(t, modelNightsOf(t, failed), 1, 0)
	})
	t.Run("retry SUCCESS after FAILED is one night, good", func(t *testing.T) {
		checkNights(t, modelNightsOf(t, failed, retry), 1, 1)
	})
}

// RPT-007: a night is good only when every FY pass outcome is IsGood or RETIRED and at least
// one is IsGood (16 s6.2 step 2). The pass outcome is the row with the highest id of its FY.
func TestRPT007_NightNeedsEveryPassOKAndOneGood(t *testing.T) {
	sched := ist(2026, 11, 18, 18, 0)
	cases := []struct {
		name        string
		rows        []store.Run
		total, good int
	}{
		{
			name: "two FY passes, one FAILED: not good",
			rows: []store.Run{
				modelRun(1, "scheduled", "FY25-26", "SUCCESS", sched),
				modelRun(2, "scheduled", "FY26-27", "FAILED", sched),
			},
			total: 1, good: 0,
		},
		{
			name: "two FY passes, SUCCESS and COPY_ONLY: good",
			rows: []store.Run{
				modelRun(1, "scheduled", "FY25-26", "SUCCESS", sched),
				modelRun(2, "scheduled", "FY26-27", "COPY_ONLY", sched),
			},
			total: 1, good: 1,
		},
		{
			name: "PARTIAL pass beside SUCCESS: not good",
			rows: []store.Run{
				modelRun(1, "scheduled", "FY25-26", "SUCCESS", sched),
				modelRun(2, "scheduled", "FY26-27", "PARTIAL", sched),
			},
			total: 1, good: 0,
		},
		{
			name: "RETIRED pass beside SUCCESS: good",
			rows: []store.Run{
				modelRun(1, "scheduled", "FY25-26", "RETIRED", sched),
				modelRun(2, "scheduled", "FY26-27", "SUCCESS", sched),
			},
			total: 1, good: 1,
		},
		{
			name: "RETIRED pass only: not good (no IsGood pass)",
			rows: []store.Run{
				modelRun(1, "scheduled", "FY25-26", "RETIRED", sched),
			},
			total: 1, good: 0,
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			checkNights(t, modelNightsOf(t, c.rows...), c.total, c.good)
		})
	}
}

// RPT-008: a MISSED gap row with detail.missed_count = n counts n nights, none of them good
// (16 s6.2 step 1). Without the key the gap counts one night.
func TestRPT008_MissedGapCountsItsNights(t *testing.T) {
	gap := func(detail string) store.Run {
		r := modelRun(1, "scheduled", "", "MISSED", ist(2026, 11, 19, 18, 0))
		r.DetailJSON = detail
		return r
	}
	good := modelRun(2, "scheduled", "FY26-27", "SUCCESS", ist(2026, 11, 18, 18, 0))

	t.Run("gap with missed_count 3 alone: 3 nights, none good", func(t *testing.T) {
		checkNights(t, modelNightsOf(t, gap(`{"missed_count":3}`)), 3, 0)
	})
	t.Run("gap of 3 beside one good night: 4 nights, 1 good", func(t *testing.T) {
		checkNights(t, modelNightsOf(t, good, gap(`{"missed_count":3}`)), 4, 1)
	})
	t.Run("gap without missed_count: 1 night, none good", func(t *testing.T) {
		checkNights(t, modelNightsOf(t, gap("{}")), 1, 0)
	})
}

// RPT-009: manual runs are not nights. They are left out of the totals, and a failed manual run
// shows up as an exception instead.
func TestRPT009_ManualRunsAreNotNights(t *testing.T) {
	in := modelHealthy()
	manualFailed := modelRun(2, "manual", "FY26-27", "FAILED", ist(2026, 11, 20, 10, 30))
	manualOK := modelRun(3, "manual", "FY26-27", "SUCCESS", ist(2026, 11, 21, 15, 0))
	in.Targets[0].BackupRows = append(in.Targets[0].BackupRows, manualFailed, manualOK)

	m := Build(in)
	if len(m.Targets) != 1 {
		t.Fatalf("Targets = %d, want 1", len(m.Targets))
	}
	checkNights(t, m.Targets[0], 1, 1)

	if len(m.Exceptions) != 1 {
		t.Fatalf("Exceptions = %d, want 1 (the manual FAILED run only)", len(m.Exceptions))
	}
	ex := m.Exceptions[0]
	if ex.RunID != 2 {
		t.Errorf("Exception RunID = %d, want 2", ex.RunID)
	}
	if want := status.Label(status.Failed, "", 0); ex.StatusLabel != want {
		t.Errorf("Exception StatusLabel = %q, want %q", ex.StatusLabel, want)
	}
	if m.Badge != BadgeAttentionNeeded {
		t.Errorf("Badge = %q, want %q (exception rule 7)", m.Badge, BadgeAttentionNeeded)
	}
}

// modelRule6 returns a mutation that opens one incident of the given kind and class.
func modelRule6(kind, class, fault string) func(in *Input) {
	return func(in *Input) {
		in.OpenIncidents = []store.Incident{modelIncident(kind, class, fault, ist(2026, 11, 20, 9, 0))}
	}
}

// RPT-010: each badge rule on its own (16 s6.5). AT RISK rules 1-4, ATTENTION NEEDED rules 5-10.
// wantReasons is the exact length of BadgeReasons (one reason per matching rule); 0 means at least one.
// Isolation is exact only where the fixture reaches no other rule. A not-good backup night is always an
// exception, so rule 2 and rule 5 fixtures also match rule 7. An AUDIT_FAILED or AUDIT_INCOMPLETE audit
// row is always an exception too, so rule 4 and rule 8 fixtures also match rule 7. Those cases assert
// the badge and the reason count only where the count is unambiguous (see the decision log).
func TestRPT010_BadgeEachRuleIsolated(t *testing.T) {
	cases := []struct {
		name        string
		mutate      func(in *Input)
		wantBadge   Badge
		wantReasons int
	}{
		{
			name: "rule 1: no backup rows (AT RISK)",
			mutate: func(in *Input) {
				in.Targets[0].BackupRows = nil
			},
			wantBadge: BadgeAtRisk, wantReasons: 1,
		},
		{
			name: "rule 2: a night with no good pass (AT RISK)",
			mutate: func(in *Input) {
				in.Targets[0].BackupRows = []store.Run{
					modelRun(1, "scheduled", "FY26-27", "FAILED", ist(2026, 11, 18, 18, 0)),
				}
			},
			wantBadge: BadgeAtRisk, wantReasons: 0,
		},
		{
			name: "rule 3: open ACTION run_failed incident (AT RISK)",
			mutate: func(in *Input) {
				in.OpenIncidents = []store.Incident{
					modelIncident("ACTION", "run_failed", "AAM-CLD-01", ist(2026, 11, 20, 9, 0)),
				}
			},
			wantBadge: BadgeAtRisk, wantReasons: 1,
		},
		{
			name: "rule 4: newest audit is AUDIT_FAILED (AT RISK)",
			mutate: func(in *Input) {
				audit := modelAudit(101, "AUDIT_FAILED", ist(2026, 11, 22, 6, 0))
				in.Targets[0].AuditRows = []store.Run{audit}
				in.Targets[0].LastAudit = &audit
			},
			wantBadge: BadgeAtRisk, wantReasons: 0,
		},
		{
			name: "rule 5: one good night and one not good (ATTENTION NEEDED)",
			mutate: func(in *Input) {
				in.Targets[0].BackupRows = append(in.Targets[0].BackupRows,
					modelRun(2, "scheduled", "FY26-27", "FAILED", ist(2026, 11, 19, 18, 0)))
			},
			wantBadge: BadgeAttentionNeeded, wantReasons: 2,
		},
		{
			name:      "rule 6: open copy_only ACTION incident (ATTENTION NEEDED)",
			mutate:    modelRule6("ACTION", "copy_only", "AAM-DEL-01"),
			wantBadge: BadgeAttentionNeeded, wantReasons: 1,
		},
		{
			name:      "rule 6: open locked ACTION incident (ATTENTION NEEDED)",
			mutate:    modelRule6("ACTION", "locked", "AAM-LCK-01"),
			wantBadge: BadgeAttentionNeeded, wantReasons: 1,
		},
		{
			name:      "rule 6: open retired_changed WARNING incident (ATTENTION NEEDED)",
			mutate:    modelRule6("WARNING", "retired_changed", "AAM-FY-02"),
			wantBadge: BadgeAttentionNeeded, wantReasons: 1,
		},
		{
			name:      "rule 6: open shutdown WARNING incident (ATTENTION NEEDED)",
			mutate:    modelRule6("WARNING", "shutdown", "AAM-NAS-06"),
			wantBadge: BadgeAttentionNeeded, wantReasons: 1,
		},
		{
			name:      "rule 6: any open WARNING incident (ATTENTION NEEDED)",
			mutate:    modelRule6("WARNING", "run_failed", "AAM-RUN-01"),
			wantBadge: BadgeAttentionNeeded, wantReasons: 1,
		},
		{
			name: "rule 7: a failed manual run is an exception (ATTENTION NEEDED)",
			mutate: func(in *Input) {
				in.Targets[0].BackupRows = append(in.Targets[0].BackupRows,
					modelRun(2, "manual", "FY26-27", "FAILED", ist(2026, 11, 20, 10, 30)))
			},
			wantBadge: BadgeAttentionNeeded, wantReasons: 1,
		},
		{
			name: "rule 8: newest audit is AUDIT_INCOMPLETE (ATTENTION NEEDED)",
			mutate: func(in *Input) {
				audit := modelAudit(101, "AUDIT_INCOMPLETE", ist(2026, 11, 22, 6, 0))
				in.Targets[0].AuditRows = []store.Run{audit}
				in.Targets[0].LastAudit = &audit
			},
			wantBadge: BadgeAttentionNeeded, wantReasons: 2,
		},
		{
			name: "rule 9: a mail failed (ATTENTION NEEDED)",
			mutate: func(in *Input) {
				in.Notifications = append(in.Notifications, modelMail(2, "FAILED_PERM"))
			},
			wantBadge: BadgeAttentionNeeded, wantReasons: 1,
		},
		{
			name: "rule 10: target in first upload (ATTENTION NEEDED)",
			mutate: func(in *Input) {
				in.Targets[0].FirstUpload = true
			},
			wantBadge: BadgeAttentionNeeded, wantReasons: 1,
		},
		{
			name: "rule 10 with a failed night: first upload is not AT RISK (rule 2 excluded)",
			mutate: func(in *Input) {
				in.Targets[0].FirstUpload = true
				in.Targets[0].BackupRows = []store.Run{
					modelRun(1, "scheduled", "FY26-27", "FAILED", ist(2026, 11, 18, 18, 0)),
				}
			},
			wantBadge: BadgeAttentionNeeded, wantReasons: 3,
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			in := modelHealthy()
			c.mutate(&in)
			m := Build(in)
			if m.Badge != c.wantBadge {
				t.Errorf("Badge = %q, want %q (reasons %v)", m.Badge, c.wantBadge, m.BadgeReasons)
			}
			if c.wantReasons == 0 {
				if len(m.BadgeReasons) == 0 {
					t.Error("BadgeReasons is empty, want at least one reason")
				}
			} else if len(m.BadgeReasons) != c.wantReasons {
				t.Errorf("len(BadgeReasons) = %d, want %d: %v", len(m.BadgeReasons), c.wantReasons, m.BadgeReasons)
			}
		})
	}
}

// RPT-011: every night good, no incidents, mail ok: PROTECTED with no reasons.
func TestRPT011_HealthyWeekIsProtected(t *testing.T) {
	m := Build(modelHealthy())
	if m.Badge != BadgeProtected {
		t.Errorf("Badge = %q, want %q (reasons %v)", m.Badge, BadgeProtected, m.BadgeReasons)
	}
	if len(m.BadgeReasons) != 0 {
		t.Errorf("BadgeReasons = %v, want none", m.BadgeReasons)
	}
	if m.NoBackups {
		t.Error("NoBackups = true, want false")
	}
	if len(m.OpenDecisions) != 0 || len(m.Exceptions) != 0 {
		t.Errorf("OpenDecisions = %d, Exceptions = %d, want 0 and 0", len(m.OpenDecisions), len(m.Exceptions))
	}
	if m.Mail.Sent != 1 || m.Mail.Failed != 0 {
		t.Errorf("Mail sent/failed = %d/%d, want 1/0", m.Mail.Sent, m.Mail.Failed)
	}
}

// RPT-012: a period with no backup rows still builds: NoBackups (AAM-RPT-01), AT RISK by rule 1,
// and a timeline of the 7 IST dates of the week with "-" for every night (16 s6.4).
func TestRPT012_EmptyPeriodIsNoBackupsAtRisk(t *testing.T) {
	in := modelHealthy()
	in.Targets = []TargetInput{{Target: modelTarget}}
	in.Notifications = nil

	m := Build(in)
	if !m.NoBackups {
		t.Error("NoBackups = false, want true (line AAM-RPT-01)")
	}
	if m.Badge != BadgeAtRisk {
		t.Errorf("Badge = %q, want %q (reasons %v)", m.Badge, BadgeAtRisk, m.BadgeReasons)
	}
	if len(m.BadgeReasons) != 1 {
		t.Errorf("len(BadgeReasons) = %d, want 1 (rule 1 only): %v", len(m.BadgeReasons), m.BadgeReasons)
	}
	if len(m.Targets) != 1 {
		t.Fatalf("Targets = %d, want 1", len(m.Targets))
	}
	checkNights(t, m.Targets[0], 0, 0)
	if len(m.Timeline) != 7 {
		t.Fatalf("Timeline = %d days, want 7 (Tue..Mon)", len(m.Timeline))
	}
	for i, day := range m.Timeline {
		if got := day.Cells[modelTarget]; got != "-" {
			t.Errorf("Timeline[%d] cell = %q, want \"-\"", i, got)
		}
	}
}

// RPT-013: open decisions are open incidents of classes blocked, copy_only, locked, final and
// retired_changed, ordered by opened_at (16 s6.4). Other classes are not decisions.
func TestRPT013_OpenDecisionsListed(t *testing.T) {
	in := modelHealthy()
	in.OpenIncidents = []store.Incident{
		modelIncident("ACTION", "copy_only", "AAM-DEL-01", ist(2026, 11, 20, 9, 0)),
		modelIncident("ACTION", "blocked", "AAM-DST-10", ist(2026, 11, 19, 9, 0)),
		modelIncident("ACTION", "run_failed", "AAM-CLD-01", ist(2026, 11, 19, 10, 0)),
	}

	m := Build(in)
	if len(m.OpenDecisions) != 2 {
		t.Fatalf("OpenDecisions = %d, want 2 (blocked, copy_only)", len(m.OpenDecisions))
	}
	want := []struct {
		class, code string
		since       time.Time
	}{
		{"blocked", "AAM-DST-10", ist(2026, 11, 19, 9, 0)},
		{"copy_only", "AAM-DEL-01", ist(2026, 11, 20, 9, 0)},
	}
	for i, w := range want {
		got := m.OpenDecisions[i]
		if got.Class != w.class || got.Code != w.code || got.Target != modelTarget || !got.Since.Equal(w.since) {
			t.Errorf("OpenDecisions[%d] = class %q code %q target %q since %s; want class %q code %q target %q since %s",
				i, got.Class, got.Code, got.Target, fmtIST(got.Since), w.class, w.code, modelTarget, fmtIST(w.since))
		}
	}
}

// RPT-014: mail line (16 s6.4). Sent counts SENT. Failed counts FAILED_TEMP, FAILED_PERM and
// NO_RECIPIENTS. HELD and SUPPRESSED are not mails and count nothing.
func TestRPT014_MailLine(t *testing.T) {
	cases := []struct {
		name                 string
		outcomes             []string
		wantSent, wantFailed int
		wantText             string
	}{
		{
			name:     "no failed mail; HELD and SUPPRESSED ignored",
			outcomes: append(modelRepeat("SENT", 3), "HELD", "SUPPRESSED"),
			wantSent: 3, wantFailed: 0,
			wantText: "Alert mail is working: you are reading this report.",
		},
		{
			name:     "2 of 10 failed",
			outcomes: append(modelRepeat("SENT", 8), "FAILED_TEMP", "FAILED_PERM"),
			wantSent: 8, wantFailed: 2,
			wantText: "Mail problems: 2 of 10 mails could not be sent in this period. Open the dashboard.",
		},
		{
			name:     "1 NO_RECIPIENTS and 9 SENT: NO_RECIPIENTS counts as failed; HELD and SUPPRESSED ignored",
			outcomes: append(append(modelRepeat("SENT", 9), "NO_RECIPIENTS", "HELD"), "SUPPRESSED"),
			wantSent: 9, wantFailed: 1,
			wantText: "Mail problems: 1 of 10 mails could not be sent in this period. Open the dashboard.",
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			in := modelHealthy()
			in.Notifications = nil
			for i, out := range c.outcomes {
				in.Notifications = append(in.Notifications, modelMail(int64(i+1), out))
			}
			m := Build(in)
			if m.Mail.Sent != c.wantSent || m.Mail.Failed != c.wantFailed {
				t.Errorf("Mail sent/failed = %d/%d, want %d/%d", m.Mail.Sent, m.Mail.Failed, c.wantSent, c.wantFailed)
			}
			if m.Mail.Text != c.wantText {
				t.Errorf("Mail.Text = %q, want %q", m.Mail.Text, c.wantText)
			}
		})
	}
}
