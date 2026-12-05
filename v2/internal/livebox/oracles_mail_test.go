//go:build livebox

package livebox

import (
	"context"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/notify"
	"aam/internal/store"
)

// Fixtures for LB-ORA-12..17 (GO-MAIL-01, GO-M1..M5). Every test runs on a real store.Open aam.db. Notifications
// and incidents are written through the store methods the notifier uses (InsertNotification, PutIncident).

const (
	orrSubjReport    = "[AAM Backup REPORT] Firm - Weekly backup report 2027-W14"
	orrSubjRun07     = "[AAM Backup INFO] Firm - The first full backup is complete"
	orrSubjDelAction = "[AAM Backup ACTION] Firm - The source folder is empty but the backup has files"
)

// orrMailDB inserts notifications and incidents into a fresh store.
type orrMailDB struct {
	t  *testing.T
	db *store.DB
}

func orrMailFixture(t *testing.T) orrMailDB {
	t.Helper()
	return orrMailDB{t: t, db: orrOpen(t)}
}

// mail records a notification. Outcome defaults to SENT and audience to alerts.
func (m orrMailDB) mail(n store.Notification) {
	m.t.Helper()
	if n.Outcome == "" {
		n.Outcome = "SENT"
	}
	if n.Audience == "" {
		n.Audience = "alerts"
	}
	if _, err := m.db.InsertNotification(context.Background(), n); err != nil {
		m.t.Fatalf("InsertNotification: %v", err)
	}
}

func (m orrMailDB) incident(inc store.Incident) {
	m.t.Helper()
	if inc.OpenedAt.IsZero() {
		inc.OpenedAt = orrDay
	}
	if err := m.db.PutIncident(context.Background(), inc); err != nil {
		m.t.Fatalf("PutIncident %s: %v", inc.Key, err)
	}
}

func (m orrMailDB) checks(day PlannedDay, rules MailRules, sink []SinkMail) []Check {
	m.t.Helper()
	out, err := MailChecks(context.Background(), m.db, day, rules, sink)
	if err != nil {
		m.t.Fatalf("MailChecks: %v", err)
	}
	return out
}

func orrStrPtr(s string) *string { return &s }

// ---- LB-ORA-12 GO-MAIL-01: exact counts of SENT mails per (kind, code) ----

func TestLBORA12MailExactCounts(t *testing.T) {
	planned := []PlannedMail{
		{Kind: "REPORT", Code: "weekly", Audience: "reports", Count: 1},
		{Kind: "INFO", Code: "AAM-RUN-07", Audience: "alerts", Count: 1},
	}
	day := PlannedDay{Date: orrDay, Mails: planned}
	report := store.Notification{Kind: "REPORT", Audience: "reports", Subject: orrSubjReport,
		CreatedAt: orrIST(2027, time.April, 5, 8, 0)}
	run07 := store.Notification{Kind: "INFO", Audience: "alerts", Subject: orrSubjRun07,
		CreatedAt: orrIST(2027, time.April, 5, 2, 30)}
	get := func(t *testing.T, m orrMailDB) Check {
		return orrFind(t, m.checks(day, MailRules{}, nil), "GO-MAIL-01")
	}

	t.Run("pass exact counts, failed-temp and suppressed rows are not counted", func(t *testing.T) {
		m := orrMailFixture(t)
		m.mail(report)
		m.mail(run07)
		failed := report
		failed.Outcome = "FAILED_TEMP"
		failed.CreatedAt = orrIST(2027, time.April, 5, 8, 5)
		m.mail(failed)
		m.mail(store.Notification{Kind: "INFO", Audience: "alerts", Subject: orrSubjRun07, Outcome: "SUPPRESSED",
			CreatedAt: orrIST(2027, time.April, 5, 3, 0)})
		orrWant(t, get(t, m), Pass)
	})
	t.Run("fail planned weekly report not sent", func(t *testing.T) {
		m := orrMailFixture(t)
		m.mail(run07)
		c := get(t, m)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "REPORT weekly sent 0, expected 1")
	})
	t.Run("fail duplicate AAM-RUN-07 when one is planned", func(t *testing.T) {
		m := orrMailFixture(t)
		m.mail(report)
		m.mail(run07)
		second := run07
		second.CreatedAt = orrIST(2027, time.April, 5, 4, 0)
		m.mail(second)
		c := get(t, m)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "INFO AAM-RUN-07 sent 2, expected 1")
	})
	t.Run("fail ACTION mail sent on a day that plans none", func(t *testing.T) {
		m := orrMailFixture(t)
		m.mail(report)
		m.mail(run07)
		m.incident(store.Incident{Key: notify.IncidentKey("blocked", "nas", "FY26-27", faults.CodeSRC03, ""),
			Class: "blocked", Kind: "ACTION", FaultCode: faults.CodeSRC03, Target: "nas", FY: "FY26-27",
			Job: "backup", OpenedAt: orrDay})
		m.mail(store.Notification{IncidentKey: orrStrPtr(notify.IncidentKey("blocked", "nas", "FY26-27", faults.CodeSRC03, "")),
			Kind: "ACTION", Audience: "alerts", Subject: orrSubjDelAction, CreatedAt: orrIST(2027, time.April, 5, 9, 0)})
		c := get(t, m)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "ACTION mails sent 1, expected 0")
	})
}

// ---- LB-ORA-13 GO-M1: repeat spacing per incident key against notify.NextRepeatAt ----

// orrM1Check builds one blocked incident (critical or not) whose SENT mails are at sends, then runs MailChecks
// on day.
func orrM1Check(t *testing.T, critical bool, sends []time.Time, day time.Time) Check {
	t.Helper()
	m := orrMailFixture(t)
	key := notify.IncidentKey("blocked", "cloud", "FY26-27", faults.CodeSRC03, "")
	first, last := sends[0], sends[len(sends)-1]
	m.incident(store.Incident{Key: key, Class: "blocked", Kind: "ACTION", FaultCode: faults.CodeSRC03,
		Target: "cloud", FY: "FY26-27", Job: "backup", OpenedAt: first, FirstMailedAt: &first,
		LastSentAt: &last, Sends: len(sends), Critical: critical})
	for _, at := range sends {
		m.mail(store.Notification{IncidentKey: orrStrPtr(key), Kind: "ACTION", Audience: "alerts",
			Subject: orrSubjDelAction, CreatedAt: at})
	}
	return orrFind(t, m.checks(PlannedDay{Date: day}, MailRules{}, nil), "GO-M1")
}

func TestLBORA13RepeatCadenceLadder(t *testing.T) {
	// P164: a critical incident is reminded every 7 d after its last mail (notify.NextRepeatAt); a non-critical
	// one has no reminder, and GO-M1 then only holds two sends of the key minResendGap (12 h) apart.
	t0 := orrIST(2027, time.April, 5, 2, 0)
	w1 := t0.Add(7 * 24 * time.Hour)  // 2027-04-12 02:00
	w2 := t0.Add(14 * 24 * time.Hour) // 2027-04-19 02:00

	t.Run("critical cadence matches notify.NextRepeatAt", func(t *testing.T) {
		got, ok := notify.NextRepeatAt("blocked", "ACTION", true, t0, t0, 1)
		if !ok || !got.Equal(w1) {
			t.Fatalf("NextRepeatAt critical: got %v ok=%v, want %v", got, ok, w1)
		}
		if _, ok := notify.NextRepeatAt("blocked", "ACTION", false, t0, t0, 1); ok {
			t.Fatal("NextRepeatAt non-critical: want no reminder")
		}
	})
	t.Run("pass critical reminder exactly 7 d after the first", func(t *testing.T) {
		orrWant(t, orrM1Check(t, true, []time.Time{t0, w1}, w1), Pass)
	})
	t.Run("fail critical reminder 1 h early", func(t *testing.T) {
		early := w1.Add(-time.Hour)
		c := orrM1Check(t, true, []time.Time{t0, early}, early)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "earliest allowed")
	})
	t.Run("pass second critical reminder 7 d after the first reminder", func(t *testing.T) {
		orrWant(t, orrM1Check(t, true, []time.Time{t0, w1, w2}, w2), Pass)
	})
	t.Run("fail non-critical second send 11 h after the first", func(t *testing.T) {
		at := t0.Add(11 * time.Hour)
		orrWant(t, orrM1Check(t, false, []time.Time{t0, at}, at), Fail)
	})
	t.Run("pass non-critical second send 24 h later (key raised again)", func(t *testing.T) {
		at := t0.Add(24 * time.Hour)
		orrWant(t, orrM1Check(t, false, []time.Time{t0, at}, at), Pass)
	})
}

// A RESOLVED mail closes the incident and is not a repeat, however soon it follows the last send.
func TestLBORA13ResolvedIsNotARepeat(t *testing.T) {
	t0 := orrIST(2027, time.April, 5, 2, 0)
	m := orrMailFixture(t)
	key := notify.IncidentKey("blocked", "cloud", "FY26-27", faults.CodeSRC03, "")
	end := t0.Add(time.Hour)
	m.incident(store.Incident{Key: key, Class: "blocked", Kind: "ACTION", FaultCode: faults.CodeSRC03,
		Target: "cloud", FY: "FY26-27", Job: "backup", OpenedAt: t0, FirstMailedAt: &t0, LastSentAt: &t0, Sends: 1, ClosedAt: &end})
	for kind, at := range map[string]time.Time{"ACTION": t0, "RESOLVED": end} {
		m.mail(store.Notification{IncidentKey: orrStrPtr(key), Kind: kind, Audience: "alerts", Subject: orrSubjDelAction, CreatedAt: at})
	}
	orrWant(t, orrFind(t, m.checks(PlannedDay{Date: t0}, MailRules{}, nil), "GO-M1"), Pass)
}

// ---- LB-ORA-14 GO-M2: no problem mail on a healthy day ----

func TestLBORA14HealthyDayQuiet(t *testing.T) {
	day := orrIST(2027, time.April, 7, 0, 0)
	at := day.Add(10 * time.Hour)
	run := func(t *testing.T, rules MailRules, mails ...store.Notification) Check {
		m := orrMailFixture(t)
		for _, n := range mails {
			m.mail(n)
		}
		return orrFind(t, m.checks(PlannedDay{Date: day}, rules, nil), "GO-M2")
	}
	action := store.Notification{Kind: "ACTION", Audience: "alerts", Subject: orrSubjDelAction, CreatedAt: at}

	t.Run("pass quiet healthy day with only a report", func(t *testing.T) {
		report := store.Notification{Kind: "REPORT", Audience: "reports", Subject: orrSubjReport, CreatedAt: at}
		orrWant(t, run(t, MailRules{}, report), Pass)
	})
	t.Run("fail ACTION mail on a healthy day", func(t *testing.T) {
		c := run(t, MailRules{}, action)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "ACTION mail on a healthy day")
	})
	t.Run("pass ACTION on an injection day", func(t *testing.T) {
		orrWant(t, run(t, MailRules{InjectionDays: []time.Time{day}}, action), Pass)
	})
	t.Run("pass ACTION on the day after an injection day", func(t *testing.T) {
		orrWant(t, run(t, MailRules{InjectionDays: []time.Time{orrIST(2027, time.April, 6, 12, 0)}}, action), Pass)
	})
	t.Run("fail critical incident mail on a healthy day", func(t *testing.T) {
		m := orrMailFixture(t)
		key := notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeSYS13, "")
		m.incident(store.Incident{Key: key, Class: "run_failed", Kind: "INFO", Critical: true,
			FaultCode: faults.CodeSYS13, Target: "cloud", FY: "FY26-27", Job: "backup"})
		m.mail(store.Notification{IncidentKey: orrStrPtr(key), Kind: "INFO", Audience: "alerts",
			Subject: orrSubjRun07, CreatedAt: at})
		orrWant(t, orrFind(t, m.checks(PlannedDay{Date: day}, MailRules{}, nil), "GO-M2"), Fail)
	})
}

// ---- LB-ORA-15 GO-M3: at most 4 ACTION and WARNING mails per day ----

func TestLBORA15ProblemMailLimit(t *testing.T) {
	day := orrIST(2027, time.April, 7, 0, 0)
	run := func(t *testing.T, kinds ...string) Check {
		m := orrMailFixture(t)
		for i, k := range kinds {
			m.mail(store.Notification{Kind: k, Audience: "alerts", Subject: orrSubjDelAction,
				CreatedAt: day.Add(time.Duration(i+1) * time.Hour)})
		}
		// Injection day so that GO-M2 cannot interfere; GO-M3 only counts ACTION and WARNING.
		return orrFind(t, m.checks(PlannedDay{Date: day}, MailRules{InjectionDays: []time.Time{day}}, nil), "GO-M3")
	}

	t.Run("pass four problem mails and INFO does not count", func(t *testing.T) {
		orrWant(t, run(t, "ACTION", "WARNING", "ACTION", "WARNING", "INFO", "INFO", "INFO"), Pass)
	})
	t.Run("fail five problem mails", func(t *testing.T) {
		c := run(t, "ACTION", "ACTION", "ACTION", "WARNING", "WARNING")
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "5 ACTION/WARNING mails, limit 4")
	})
}

// ---- LB-ORA-16 GO-M4: at most one catch-up mail per target/FY/class after an outage ----

func TestLBORA16OutageCatchUp(t *testing.T) {
	// The outage ends 4 Apr 12:00; the 24 h catch-up window closes 5 Apr 12:00, so the check runs on 5 Apr.
	outage := []Window{{Start: orrIST(2027, time.April, 4, 0, 0), End: orrIST(2027, time.April, 4, 12, 0)}}
	day := orrIST(2027, time.April, 5, 0, 0)
	k1 := notify.IncidentKey("run_failed", "cloud", "FY26-27", "AAM-RUN-01", "")
	k2 := notify.IncidentKey("run_failed", "cloud", "FY26-27", "AAM-RUN-02", "")
	run := func(t *testing.T, mails ...store.Notification) Check {
		m := orrMailFixture(t)
		for _, key := range []string{k1, k2} {
			m.incident(store.Incident{Key: key, Class: "run_failed", Kind: "ACTION", FaultCode: "AAM-RUN-01",
				Target: "cloud", FY: "FY26-27", Job: "backup"})
		}
		for _, n := range mails {
			m.mail(n)
		}
		return orrFind(t, m.checks(PlannedDay{Date: day}, MailRules{Outages: outage}, nil), "GO-M4")
	}
	act := func(key string, at time.Time) store.Notification {
		return store.Notification{IncidentKey: orrStrPtr(key), Kind: "ACTION", Audience: "alerts",
			Subject: orrSubjDelAction, CreatedAt: at}
	}

	t.Run("pass one catch-up mail", func(t *testing.T) {
		orrWant(t, run(t, act(k1, orrIST(2027, time.April, 4, 13, 0))), Pass)
	})
	t.Run("fail two catch-up mails for one target/FY/class", func(t *testing.T) {
		c := run(t, act(k1, orrIST(2027, time.April, 4, 13, 0)), act(k2, orrIST(2027, time.April, 4, 14, 0)))
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "2 catch-up mails for target=cloud fy=FY26-27 class=run_failed")
	})
	t.Run("pass mail after the window does not count", func(t *testing.T) {
		orrWant(t, run(t, act(k1, orrIST(2027, time.April, 4, 13, 0)), act(k2, orrIST(2027, time.April, 5, 13, 0))), Pass)
	})
}

// ---- LB-ORA-17 GO-M5: audiences and RCPT TO ----

func TestLBORA17AudienceAndRcptTo(t *testing.T) {
	day := orrIST(2027, time.April, 7, 0, 0)
	at := day.Add(10 * time.Hour)
	rules := MailRules{
		ReportRcpts: []string{"reports@aam-lane.invalid"},
		AlertRcpts:  []string{"alerts@aam-lane.invalid"},
	}
	rid, aid := "<r1@aam-lane>", "<a1@aam-lane>"
	report := store.Notification{Kind: "REPORT", Audience: "reports", Subject: orrSubjReport,
		MessageID: &rid, CreatedAt: at}
	alert := store.Notification{Kind: "ACTION", Audience: "alerts", Subject: orrSubjDelAction,
		MessageID: &aid, CreatedAt: at}
	run := func(t *testing.T, sink []SinkMail, mails ...store.Notification) Check {
		m := orrMailFixture(t)
		for _, n := range mails {
			m.mail(n)
		}
		return orrFind(t, m.checks(PlannedDay{Date: day}, rules, sink), "GO-M5")
	}

	t.Run("pass reports to reports list, alerts to alerts list", func(t *testing.T) {
		sink := []SinkMail{
			{MessageID: rid, RcptTo: []string{"Reports@AAM-LANE.invalid"}},
			{MessageID: aid, RcptTo: []string{"alerts@aam-lane.invalid"}},
		}
		orrWant(t, run(t, sink, report, alert), Pass)
	})
	t.Run("fail alert delivered to the reports list", func(t *testing.T) {
		sink := []SinkMail{
			{MessageID: rid, RcptTo: []string{"reports@aam-lane.invalid"}},
			{MessageID: aid, RcptTo: []string{"reports@aam-lane.invalid"}},
		}
		c := run(t, sink, report, alert)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "sent to reports@aam-lane.invalid")
	})
	t.Run("fail notification message not in the sink", func(t *testing.T) {
		c := run(t, []SinkMail{{MessageID: rid, RcptTo: []string{"reports@aam-lane.invalid"}}}, report, alert)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "not in the sink")
	})
	t.Run("fail sent mail without a message id", func(t *testing.T) {
		noID := alert
		noID.MessageID = nil
		c := run(t, []SinkMail{{MessageID: rid, RcptTo: []string{"reports@aam-lane.invalid"}}}, report, noID)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, "no message id")
	})
	t.Run("fail unknown audience", func(t *testing.T) {
		odd := alert
		odd.Audience = "dashboard"
		c := run(t, []SinkMail{{MessageID: rid, RcptTo: []string{"reports@aam-lane.invalid"}},
			{MessageID: aid, RcptTo: []string{"alerts@aam-lane.invalid"}}}, report, odd)
		orrWant(t, c, Fail)
		orrHasEvidence(t, c, `has audience "dashboard"`)
	})
}
