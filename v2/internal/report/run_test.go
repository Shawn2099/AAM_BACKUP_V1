package report

// M6-C20a test writer file: report.Run, the scheduled report driver (spec 16 s3, s6.10) that the runner
// calls through ReportRunner (spec 07 s3, s6.14). Run computes the period from scheduledFor (Weekly or
// Monthly, 16 s6.1), reads the rows and notifications of the period from the store, builds the Model,
// renders HTML and CSV, sends through notify.SendReport and maps the outcome to a status and a fault.
//
// Spec rows owned here (16 s13): RPT-022 (Run sends via notify with CSV), RPT-023 (Run mail 535),
// RPT-025 (Run mail other failures). New rows RPT-026..037 continue the table after RPT-025 (RPT-024 is
// the M7 PDF row and is not used here).
//
// ID NOTE: csv_test.go (M6-C13) already names tests TestRPT022_* and TestRPT023_* for CSV rules. Those
// names are not reused here: the tests in this file are named TestRPT022Run_*, TestRPT023Run_* and
// TestRPT025Run_*, so the two files do not collide. The ID clash itself is for Opus (see the report).
//
// Layer note (internal/paths/imports_test.go): report (order 2) may import notify (order 1); notify
// never imports report. This file is package report so it can use ist() from period_test.go.
//
// Rigs: most tests use runFakeSender (a fake of the ReportSender interface, no SMTP). RPT-022, RPT-023
// and RPT-025 use a real notify.Notifier whose mail goes through mail.SendWith to the loopback smtpsink.
// Every DB is a real temporary store (tempenv). The clock is fixed (runNow).
//
// The COMPILE-ONLY STUB block at the bottom of this file (BEGIN/END markers) declares ReportSender, Deps
// and Run so the package compiles before run.go exists. The code writer (M6-C20a-C) deletes that block
// and writes internal/report/run.go with the same names and signatures. Nothing else in this file changes.

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
)

const (
	runFirm       = "Firm"
	runPublicURL  = "https://aam.example.test:8443/"
	runStatusLink = "https://aam.example.test:8443/status"
	runRecipient  = "reports@example.test"
	runSMTPUser   = "alerts@example.test"
	runSMTPPass   = "app-password"
	runVersion    = "test-version"
	runCSVHeader  = "run_id,date,scheduled_for,job,target,fy,trigger,status,status_label,status_reason,fault_code,started_at,ended_at,duration_s,files_transferred,bytes_transferred,files_deleted,planned_deletes,errors,mode"
	runCSVBOM     = "\xEF\xBB\xBF"
)

// runNow is the fixed clock of every Run test: Tue 2026-11-24 09:00 IST, after the weekly period whose
// report Monday is 2026-11-23 (period [2026-11-16, 2026-11-23)).
var runNow = ist(2026, 11, 24, 9, 0)

// runFakeSender is a fake ReportSender. It records every mail and returns the scripted result.
type runFakeSender struct {
	mails []notify.ReportMail
	res   notify.ReportResult
	err   error
}

func (f *runFakeSender) SendReport(_ context.Context, r notify.ReportMail) (notify.ReportResult, error) {
	f.mails = append(f.mails, r)
	return f.res, f.err
}

// runSentSender is a fake whose every send succeeds.
func runSentSender() *runFakeSender {
	return &runFakeSender{res: notify.ReportResult{Outcome: "SENT"}}
}

// runEventLog discards Event Log writes.
type runEventLog struct{}

func (runEventLog) Info(int, string) error    { return nil }
func (runEventLog) Warning(int, string) error { return nil }
func (runEventLog) Error(int, string) error   { return nil }

// runConfig is the effective config of the report tests: firm "Firm", dashboard public URL with a trailing
// slash (notify.DashboardURL strips it), one reports recipient.
func runConfig() *config.Config {
	cfg := config.Default()
	cfg.FirmName = runFirm
	cfg.Dashboard.PublicURL = runPublicURL
	cfg.Notifications.Reports = []string{runRecipient}
	return &cfg
}

// runDeps wires Run to a temporary store, a fixed clock and the given sender.
func runDeps(env *tempenv.Env, cfg *config.Config, s ReportSender) Deps {
	return Deps{
		Store:      env.DB,
		Config:     func() *config.Config { return cfg },
		Sender:     s,
		Now:        func() time.Time { return runNow },
		AppVersion: runVersion,
	}
}

// runRow inserts one backup row of target scheduled at sched (FY from the date) and returns its run ID.
func runRow(t *testing.T, env *tempenv.Env, target string, sched time.Time, st string) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: target, FY: fy.Of(sched).Name(), PassOrder: 1,
			Trigger: "scheduled", ScheduledFor: sched, Status: st,
			AppVersion: runVersion, DetailJSON: "{}", EndedAt: &sched,
		})
		return err
	})
	if err != nil {
		t.Fatalf("insert backup row %s %s: %v", target, sched, err)
	}
	// Fixture fix (M6-C20a): the store INSERT does not write started_at, but HasGoodSince (first-upload
	// check) filters on it and a finished row always has it in production. Set it to the scheduled time.
	if err := env.DB.ExecWriterForTest(ctx, `UPDATE runs SET started_at = ? WHERE id = ?`, sched.Format(time.RFC3339), id); err != nil {
		t.Fatalf("set started_at of row %d: %v", id, err)
	}
	return id
}

// runMail inserts one notification row created at at with the given outcome.
func runMail(t *testing.T, env *tempenv.Env, outcome string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertNotification(ctx, store.Notification{
			Kind: "REPORT", Audience: "reports", Subject: "earlier mail",
			Outcome: outcome, CreatedAt: at,
		})
		return err
	})
	if err != nil {
		t.Fatalf("insert notification %s: %v", outcome, err)
	}
}

// runBaseline sets baseline_since of the cloud target.
func runBaseline(t *testing.T, env *tempenv.Env, at time.Time) {
	t.Helper()
	ctx := context.Background()
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyBaselineSince("cloud"), at)
	})
	if err != nil {
		t.Fatalf("set baseline_since: %v", err)
	}
}

// runOneMail returns the only mail the fake sender recorded, or fails the test.
func runOneMail(t *testing.T, s *runFakeSender) notify.ReportMail {
	t.Helper()
	if len(s.mails) != 1 {
		t.Fatalf("SendReport called %d times, want 1", len(s.mails))
	}
	return s.mails[0]
}

// runCSVBody returns the bytes of the single CSV attachment of a mail, or fails the test.
func runCSVBody(t *testing.T, m notify.ReportMail) []byte {
	t.Helper()
	if len(m.Attachments) != 2 {
		t.Fatalf("mail has %d attachments, want 2 (CSV + PDF)", len(m.Attachments))
	}
	return m.Attachments[0].Data
}

// runCSVRecords parses a report CSV: UTF-8 BOM first, then the exact 16 s6.8 header line, then rows.
func runCSVRecords(t *testing.T, body []byte) [][]string {
	t.Helper()
	if !bytes.HasPrefix(body, []byte(runCSVBOM)) {
		t.Fatalf("CSV does not start with the UTF-8 BOM")
	}
	recs, err := csv.NewReader(bytes.NewReader(body[len(runCSVBOM):])).ReadAll()
	if err != nil {
		t.Fatalf("CSV does not parse: %v", err)
	}
	if len(recs) == 0 || strings.Join(recs[0], ",") != runCSVHeader {
		t.Fatalf("CSV header = %q, want %q", recs, runCSVHeader)
	}
	return recs
}

// runCSVRunIDs returns the run_id column of the data rows, in file order.
func runCSVRunIDs(recs [][]string) []string {
	var ids []string
	for _, r := range recs[1:] {
		ids = append(ids, r[0])
	}
	return ids
}

// runIDStr formats run IDs the way the CSV writes them.
func runIDStr(ids ...int64) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, strconv.FormatInt(id, 10))
	}
	return out
}

// runSameStrings reports whether a and b hold the same strings in the same order.
func runSameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// runSMTPNotifier builds a real notify.Notifier whose mail goes through mail.SendWith to a loopback
// smtpsink that requires AUTH and STARTTLS. It fills the SMTP fields of cfg (the sink's address).
func runSMTPNotifier(t *testing.T, env *tempenv.Env, cfg *config.Config) (*notify.Notifier, *smtpsink.Sink) {
	t.Helper()
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: runSMTPUser, AuthPass: runSMTPPass})
	host, port := sink.Addr()
	cfg.Notifications.SMTPHost = host
	cfg.Notifications.SMTPPort = port
	cfg.Notifications.SMTPUsername = runSMTPUser
	cfg.Notifications.Sender = runSMTPUser
	n := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: runSMTPPass}, nil },
		Send: func(ctx context.Context, s mail.Settings, password string, m mail.Mail) mail.Result {
			s.RootCAs = sink.CA()
			return mail.SendWith(ctx, s, password, m, mail.Options{
				Backoff:  []time.Duration{time.Millisecond},
				Attempts: 1,
				Timeout:  2 * time.Second,
			})
		},
		EventLog: runEventLog{},
		Protect:  func(b []byte) ([]byte, error) { return b, nil },
		Paths:    env.Paths,
		Now:      func() time.Time { return runNow },
	})
	return n, sink
}

// RPT-022: a real Notifier over SMTP. A weekly Run sends one report mail to the reports audience with
// the CSV attachment named aam-weekly-2026-11-23.csv, and returns SUCCESS.
func TestRPT022Run_SendsWeeklyMailWithCSVThroughSMTP(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	n, sink := runSMTPNotifier(t, env, cfg)
	runRow(t, env, "cloud", ist(2026, 11, 18, 1, 0), "SUCCESS")

	st, fault := Run(context.Background(), runDeps(env, cfg, n), KindWeekly, ist(2026, 11, 23, 8, 0))
	if st != "SUCCESS" || fault != "" {
		t.Fatalf("Run = (%q, %q), want (SUCCESS, \"\")", st, fault)
	}
	mails := sink.Mails()
	if len(mails) != 1 {
		t.Fatalf("SMTP sink got %d mails, want 1", len(mails))
	}
	m := mails[0]
	if want := "[AAM Backup REPORT] Firm - Weekly backup report 16 Nov to 22 Nov 2026"; m.Subject != want {
		t.Errorf("subject = %q, want %q", m.Subject, want)
	}
	found := false
	for _, to := range m.To {
		if to == runRecipient {
			found = true
		}
	}
	if !found {
		t.Errorf("recipients = %v, want %q (reports audience)", m.To, runRecipient)
	}
	if !bytes.Contains(m.Data, []byte("aam-weekly-2026-11-23.csv")) {
		t.Errorf("mail carries no attachment named aam-weekly-2026-11-23.csv")
	}
}

// RPT-023: AUTH answered 535 by the real SMTP server. Run returns FAILED with AAM-MAIL-01 and no mail is
// accepted by the sink.
func TestRPT023Run_AuthRejectedFailsWithAAMMAIL01(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	n, sink := runSMTPNotifier(t, env, cfg)
	sink.FailCommand("AUTH", 1, 535, "5.7.8 Authentication credentials invalid")

	st, fault := Run(context.Background(), runDeps(env, cfg, n), KindWeekly, ist(2026, 11, 23, 8, 0))
	if st != "FAILED" || fault != "AAM-MAIL-01" {
		t.Fatalf("Run = (%q, %q), want (FAILED, AAM-MAIL-01)", st, fault)
	}
	if got := len(sink.Mails()); got != 0 {
		t.Errorf("SMTP sink accepted %d mails, want 0", got)
	}
}

// RPT-025: other SMTP failures map to AAM-MAIL-02 on every Run: three 451 replies (one attempt each),
// a 550 5.4.5 quota reply, and no reports recipient (NO_RECIPIENTS, no network send).
func TestRPT025Run_OtherMailFailuresFailWithAAMMAIL02(t *testing.T) {
	t.Run("451 temporary, three runs", func(t *testing.T) {
		env := tempenv.New(t, tempenv.Options{})
		cfg := runConfig()
		n, sink := runSMTPNotifier(t, env, cfg)
		sink.FailCommand("DATA", 3, 451, "4.3.0 try again later")
		for i := 0; i < 3; i++ {
			st, fault := Run(context.Background(), runDeps(env, cfg, n), KindWeekly, ist(2026, 11, 23, 8, 0))
			if st != "FAILED" || fault != "AAM-MAIL-02" {
				t.Fatalf("run %d = (%q, %q), want (FAILED, AAM-MAIL-02)", i+1, st, fault)
			}
		}
	})
	t.Run("550 5.4.5 quota", func(t *testing.T) {
		env := tempenv.New(t, tempenv.Options{})
		cfg := runConfig()
		n, sink := runSMTPNotifier(t, env, cfg)
		sink.FailCommand("DATA", 1, 550, "5.4.5 Daily sending quota exceeded")
		st, fault := Run(context.Background(), runDeps(env, cfg, n), KindWeekly, ist(2026, 11, 23, 8, 0))
		if st != "FAILED" || fault != "AAM-MAIL-02" {
			t.Fatalf("Run = (%q, %q), want (FAILED, AAM-MAIL-02)", st, fault)
		}
	})
	t.Run("no reports recipient", func(t *testing.T) {
		env := tempenv.New(t, tempenv.Options{})
		cfg := runConfig()
		cfg.Notifications.Reports = nil
		n, sink := runSMTPNotifier(t, env, cfg)
		st, fault := Run(context.Background(), runDeps(env, cfg, n), KindWeekly, ist(2026, 11, 23, 8, 0))
		if st != "FAILED" || fault != "AAM-MAIL-02" {
			t.Fatalf("Run = (%q, %q), want (FAILED, AAM-MAIL-02)", st, fault)
		}
		if got := len(sink.Mails()); got != 0 {
			t.Errorf("SMTP sink accepted %d mails, want 0", got)
		}
	})
}

// RPT-026: every SendReport result maps to a status and fault (16 s6.10 step 4): SENT -> SUCCESS; an
// AuthRejected result (535 or 534) -> AAM-MAIL-01; any other non-SENT outcome, quota, NO_RECIPIENTS or a
// returned error -> AAM-MAIL-02. The fake sender is used, so the mapping is tested without SMTP.
func TestRPT026Run_SendResultMapsToStatusAndFault(t *testing.T) {
	cases := []struct {
		name       string
		res        notify.ReportResult
		err        error
		wantStatus string
		wantFault  string
	}{
		{"SENT", notify.ReportResult{Outcome: "SENT", SMTPCode: 250}, nil, "SUCCESS", ""},
		{"535 auth rejected", notify.ReportResult{Outcome: "FAILED_PERM", SMTPCode: 535, AuthRejected: true}, nil, "FAILED", "AAM-MAIL-01"},
		{"534 auth rejected", notify.ReportResult{Outcome: "FAILED_PERM", SMTPCode: 534, AuthRejected: true}, nil, "FAILED", "AAM-MAIL-01"},
		{"451 temporary", notify.ReportResult{Outcome: "FAILED_TEMP", SMTPCode: 451}, nil, "FAILED", "AAM-MAIL-02"},
		{"550 quota", notify.ReportResult{Outcome: "FAILED_PERM", SMTPCode: 550, Quota: true}, nil, "FAILED", "AAM-MAIL-02"},
		{"NO_RECIPIENTS", notify.ReportResult{Outcome: "NO_RECIPIENTS"}, nil, "FAILED", "AAM-MAIL-02"},
		{"error from sender", notify.ReportResult{}, errors.New("sender broke"), "FAILED", "AAM-MAIL-02"},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			env := tempenv.New(t, tempenv.Options{})
			cfg := runConfig()
			s := &runFakeSender{res: c.res, err: c.err}
			st, fault := Run(context.Background(), runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0))
			runOneMail(t, s)
			if st != c.wantStatus || fault != c.wantFault {
				t.Errorf("Run = (%q, %q), want (%q, %q)", st, fault, c.wantStatus, c.wantFault)
			}
		})
	}
}

// RPT-027: a weekly Run from Monday 2026-11-23 08:00 builds the period [11-16, 11-23). The subject is the
// exact 03 s7.1 string (PROTECTED: no prefix), the attachment is aam-weekly-2026-11-23.csv of type
// text/csv, the HTML links to <dashboard>/status, and the CSV lists the one row of the period.
func TestRPT027Run_WeeklyPeriodSubjectAttachmentAndLinks(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	id := runRow(t, env, "cloud", ist(2026, 11, 18, 1, 0), "SUCCESS")
	s := runSentSender()

	st, fault := Run(context.Background(), runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0))
	if st != "SUCCESS" || fault != "" {
		t.Fatalf("Run = (%q, %q), want (SUCCESS, \"\")", st, fault)
	}
	m := runOneMail(t, s)
	if want := "[AAM Backup REPORT] Firm - Weekly backup report 16 Nov to 22 Nov 2026"; m.Subject != want {
		t.Errorf("subject = %q, want %q", m.Subject, want)
	}
	if len(m.Attachments) != 2 {
		t.Fatalf("attachments = %d, want 2", len(m.Attachments))
	}
	if a := m.Attachments[0]; a.Name != "aam-weekly-2026-11-23.csv" || a.ContentType != "text/csv" {
		t.Errorf("attachment[0] = (%q, %q), want (aam-weekly-2026-11-23.csv, text/csv)", a.Name, a.ContentType)
	}
	if a := m.Attachments[1]; a.Name != "aam-weekly-2026-11-23.pdf" || a.ContentType != "application/pdf" || !bytes.HasPrefix(a.Data, []byte("%PDF-")) {
		t.Errorf("attachment[1] = (%q, %q, len=%d), want (aam-weekly-2026-11-23.pdf, application/pdf, %%PDF-)", a.Name, a.ContentType, len(a.Data))
	}
	if !strings.Contains(m.HTML, runStatusLink) {
		t.Errorf("HTML has no link %q", runStatusLink)
	}
	recs := runCSVRecords(t, runCSVBody(t, m))
	if got, want := runCSVRunIDs(recs), runIDStr(id); !runSameStrings(got, want) {
		t.Errorf("CSV run IDs = %v, want %v", got, want)
	}
}

// RPT-028: period membership through Run is half-open [Start, End) in IST. A row at Sunday 23:59 (before
// Start) and a row at Monday 00:00 (End) are left out. A row at Monday 00:00 (Start) and the Sunday 23:00
// night are in. CSV rows come out ordered by scheduled_for.
func TestRPT028Run_RowsOfTheWeekAreHalfOpen(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	runRow(t, env, "cloud", ist(2026, 11, 15, 23, 59), "SUCCESS")
	start := runRow(t, env, "cloud", ist(2026, 11, 16, 0, 0), "SUCCESS")
	monday := runRow(t, env, "cloud", ist(2026, 11, 22, 23, 0), "SUCCESS")
	runRow(t, env, "cloud", ist(2026, 11, 23, 0, 0), "SUCCESS")
	s := runSentSender()

	if st, _ := Run(context.Background(), runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0)); st != "SUCCESS" {
		t.Fatalf("Run status = %q, want SUCCESS", st)
	}
	recs := runCSVRecords(t, runCSVBody(t, runOneMail(t, s)))
	if got, want := runCSVRunIDs(recs), runIDStr(start, monday); !runSameStrings(got, want) {
		t.Errorf("CSV run IDs = %v, want %v (Start and Sunday 23:00 in; Sunday 23:59 before Start and End out)", got, want)
	}
}

// RPT-029: a monthly Run from 2027-01-01 08:30 builds December 2026 ([2026-12-01, 2027-01-01)): subject
// with "Monthly backup report Dec 2026", attachment aam-monthly-2026-12.csv, and only the December rows.
func TestRPT029Run_MonthlyPeriodIsThePreviousCalendarMonth(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	runRow(t, env, "cloud", ist(2026, 11, 30, 23, 0), "SUCCESS")
	dec1 := runRow(t, env, "cloud", ist(2026, 12, 1, 0, 0), "SUCCESS")
	dec31 := runRow(t, env, "cloud", ist(2026, 12, 31, 23, 0), "SUCCESS")
	runRow(t, env, "cloud", ist(2027, 1, 1, 0, 0), "SUCCESS")
	s := runSentSender()

	st, fault := Run(context.Background(), runDeps(env, cfg, s), KindMonthly, ist(2027, 1, 1, 8, 30))
	if st != "SUCCESS" || fault != "" {
		t.Fatalf("Run = (%q, %q), want (SUCCESS, \"\")", st, fault)
	}
	m := runOneMail(t, s)
	if want := "[AAM Backup REPORT] Firm - Monthly backup report Dec 2026"; m.Subject != want {
		t.Errorf("subject = %q, want %q", m.Subject, want)
	}
	if a := m.Attachments[0]; a.Name != "aam-monthly-2026-12.csv" {
		t.Errorf("attachment name = %q, want aam-monthly-2026-12.csv", a.Name)
	}
	recs := runCSVRecords(t, runCSVBody(t, m))
	if got, want := runCSVRunIDs(recs), runIDStr(dec1, dec31); !runSameStrings(got, want) {
		t.Errorf("CSV run IDs = %v, want %v", got, want)
	}
}

// RPT-030: an empty period still produces a report (16 s1, s10): SUCCESS, one mail, the HTML carries the
// AAM-RPT-01 line, the subject has the ATTENTION prefix (badge AT RISK), and the CSV is the BOM and the
// header line only (16 s6.8).
func TestRPT030Run_EmptyPeriodStillSendsAReport(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	s := runSentSender()

	st, fault := Run(context.Background(), runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0))
	if st != "SUCCESS" || fault != "" {
		t.Fatalf("Run = (%q, %q), want (SUCCESS, \"\")", st, fault)
	}
	m := runOneMail(t, s)
	if want := "[AAM Backup REPORT] Firm - Needs Attention: Weekly backup report 16 Nov to 22 Nov 2026"; m.Subject != want {
		t.Errorf("subject = %q, want %q", m.Subject, want)
	}
	if !strings.Contains(m.HTML, "AAM-RPT-01") {
		t.Errorf("HTML has no AAM-RPT-01 line for an empty period")
	}
	if want := runCSVBOM + runCSVHeader + "\r\n"; string(runCSVBody(t, m)) != want {
		t.Errorf("CSV = %q, want BOM and header line only %q", runCSVBody(t, m), want)
	}
}

// RPT-031: idempotence per period. Two weekly Runs for the same period, and a catch-up Run on the
// Tuesday after the report Monday, give the same period, the same subject, attachment name and CSV bytes,
// and the same HTML (fixed clock, unchanged store). Run does not deduplicate sends: one call, one mail.
func TestRPT031Run_SamePeriodGivesSameOutputOnEveryRun(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	runRow(t, env, "cloud", ist(2026, 11, 18, 1, 0), "SUCCESS")
	runRow(t, env, "cloud", ist(2026, 11, 23, 1, 0), "SUCCESS")
	s := runSentSender()
	d := runDeps(env, cfg, s)

	scheduled := []time.Time{ist(2026, 11, 23, 8, 0), ist(2026, 11, 23, 8, 0), ist(2026, 11, 24, 0, 0)}
	for i, at := range scheduled {
		if st, fault := Run(context.Background(), d, KindWeekly, at); st != "SUCCESS" || fault != "" {
			t.Fatalf("run %d = (%q, %q), want (SUCCESS, \"\")", i+1, st, fault)
		}
	}
	if len(s.mails) != len(scheduled) {
		t.Fatalf("SendReport called %d times, want %d (one per Run)", len(s.mails), len(scheduled))
	}
	first := s.mails[0]
	for i, m := range s.mails {
		if m.Subject != first.Subject {
			t.Errorf("run %d subject = %q, want %q", i+1, m.Subject, first.Subject)
		}
		if m.HTML != first.HTML {
			t.Errorf("run %d HTML differs from run 1", i+1)
		}
		if len(m.Attachments) != 2 || m.Attachments[0].Name != "aam-weekly-2026-11-23.csv" || m.Attachments[1].Name != "aam-weekly-2026-11-23.pdf" {
			t.Errorf("run %d attachments = %v, want CSV + PDF for 2026-11-23", i+1, m.Attachments)
			continue
		}
		if !bytes.Equal(m.Attachments[0].Data, first.Attachments[0].Data) {
			t.Errorf("run %d CSV bytes differ from run 1", i+1)
		}
	}
}

// RPT-032: the mail line counts only notifications created inside the period (16 s6.4). A SENT and a
// FAILED_TEMP inside the week count (1 of 2 failed); a SENT before the week does not. The HTML carries the
// "Mail problems" line and the subject has the ATTENTION prefix (16 s6.5 rule 9).
func TestRPT032Run_MailLineCountsOnlyThePeriodsMails(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	runRow(t, env, "cloud", ist(2026, 11, 18, 1, 0), "SUCCESS")
	runMail(t, env, "SENT", ist(2026, 11, 15, 10, 0))
	runMail(t, env, "SENT", ist(2026, 11, 18, 10, 0))
	runMail(t, env, "FAILED_TEMP", ist(2026, 11, 19, 10, 0))
	s := runSentSender()

	if st, _ := Run(context.Background(), runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0)); st != "SUCCESS" {
		t.Fatalf("Run status = %q, want SUCCESS", st)
	}
	m := runOneMail(t, s)
	if want := "Email problems: AAM Backup could not send 1 of 2 emails in this period."; !strings.Contains(m.HTML, want) {
		t.Errorf("HTML has no %q line", want)
	}
	if !strings.Contains(m.Subject, "Needs Attention: ") {
		t.Errorf("subject = %q, want the Needs Attention prefix (mail failed in the period)", m.Subject)
	}
}

// RPT-033: FirstUpload comes from baseline_since and HasGoodSince (16 s6.10 step 2). Baseline set and no
// good run since it: ATTENTION prefix. Baseline set and a good run after it: PROTECTED, no prefix.
func TestRPT033Run_FirstUploadFromBaselineAndGoodRuns(t *testing.T) {
	t.Run("baseline set, no good run since", func(t *testing.T) {
		env := tempenv.New(t, tempenv.Options{})
		cfg := runConfig()
		runBaseline(t, env, ist(2026, 11, 10, 0, 0))
		s := runSentSender()
		if st, _ := Run(context.Background(), runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0)); st != "SUCCESS" {
			t.Fatalf("Run status = %q, want SUCCESS", st)
		}
		if m := runOneMail(t, s); !strings.Contains(m.Subject, "Needs Attention: ") {
			t.Errorf("subject = %q, want the Needs Attention prefix (first upload, no good run)", m.Subject)
		}
	})
	t.Run("baseline set, good run after it", func(t *testing.T) {
		env := tempenv.New(t, tempenv.Options{})
		cfg := runConfig()
		// Baseline under 14 days before the report: a destination never checked does not yet get the P165
		// "no full check for 14 days" warning.
		runBaseline(t, env, ist(2026, 11, 15, 0, 0))
		runRow(t, env, "cloud", ist(2026, 11, 18, 1, 0), "SUCCESS")
		s := runSentSender()
		if st, _ := Run(context.Background(), runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0)); st != "SUCCESS" {
			t.Fatalf("Run status = %q, want SUCCESS", st)
		}
		if m := runOneMail(t, s); strings.Contains(m.Subject, "Needs Attention") {
			t.Errorf("subject = %q, want no prefix (PROTECTED: a good run exists since baseline)", m.Subject)
		}
	})
}

// RPT-034: a store read error fails closed (16 s10 "disk full / DB busy"): FAILED with AAM-SYS-13 and no
// send. The store is closed before Run.
func TestRPT034Run_StoreReadErrorFailsClosedWithoutSending(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	if err := env.DB.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	s := runSentSender()

	st, fault := Run(context.Background(), runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0))
	if st != "FAILED" || fault != "AAM-SYS-13" {
		t.Fatalf("Run = (%q, %q), want (FAILED, AAM-SYS-13)", st, fault)
	}
	if len(s.mails) != 0 {
		t.Errorf("SendReport called %d times, want 0", len(s.mails))
	}
}

// RPT-035: no config loaded (Config returns nil) fails closed with AAM-SYS-13 and sends nothing. The spec
// does not name this case; the web download handler fails the same way (17 s6.13). See the report.
func TestRPT035Run_NilConfigFailsClosedWithoutSending(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	s := runSentSender()
	d := runDeps(env, nil, s)
	d.Config = func() *config.Config { return nil }

	st, fault := Run(context.Background(), d, KindWeekly, ist(2026, 11, 23, 8, 0))
	if st != "FAILED" || fault != "AAM-SYS-13" {
		t.Fatalf("Run = (%q, %q), want (FAILED, AAM-SYS-13)", st, fault)
	}
	if len(s.mails) != 0 {
		t.Errorf("SendReport called %d times, want 0", len(s.mails))
	}
}

// RPT-036: an unknown kind fails closed with AAM-SYS-13 and sends nothing. The spec does not name this
// case; the runner only dispatches weekly_report and monthly_report (07 s6.14). See the report.
func TestRPT036Run_UnknownKindFailsClosedWithoutSending(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := runConfig()
	s := runSentSender()

	st, fault := Run(context.Background(), runDeps(env, cfg, s), Kind("daily"), ist(2026, 11, 23, 8, 0))
	if st != "FAILED" || fault != "AAM-SYS-13" {
		t.Fatalf("Run = (%q, %q), want (FAILED, AAM-SYS-13)", st, fault)
	}
	if len(s.mails) != 0 {
		t.Errorf("SendReport called %d times, want 0", len(s.mails))
	}
}

// RPT-037: the nas target's rows are in the report only when [nas] is configured (16 s3: enabled targets
// are cloud, then nas when cfg.NAS != nil). Both subtests keep the cloud row.
func TestRPT037Run_NASRowsOnlyWhenNASIsConfigured(t *testing.T) {
	t.Run("no [nas] section", func(t *testing.T) {
		env := tempenv.New(t, tempenv.Options{})
		cfg := runConfig()
		cloud := runRow(t, env, "cloud", ist(2026, 11, 18, 1, 0), "SUCCESS")
		runRow(t, env, "nas", ist(2026, 11, 18, 2, 0), "SUCCESS")
		s := runSentSender()

		if st, _ := Run(context.Background(), runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0)); st != "SUCCESS" {
			t.Fatalf("Run status = %q, want SUCCESS", st)
		}
		recs := runCSVRecords(t, runCSVBody(t, runOneMail(t, s)))
		if got, want := runCSVRunIDs(recs), runIDStr(cloud); !runSameStrings(got, want) {
			t.Errorf("CSV run IDs = %v, want %v (no nas rows without [nas])", got, want)
		}
	})
	t.Run("[nas] configured", func(t *testing.T) {
		env := tempenv.New(t, tempenv.Options{})
		cfg := runConfig()
		cfg.NAS = &config.NAS{}
		cloud := runRow(t, env, "cloud", ist(2026, 11, 18, 1, 0), "SUCCESS")
		nas := runRow(t, env, "nas", ist(2026, 11, 18, 2, 0), "SUCCESS")
		s := runSentSender()

		if st, _ := Run(context.Background(), runDeps(env, cfg, s), KindWeekly, ist(2026, 11, 23, 8, 0)); st != "SUCCESS" {
			t.Fatalf("Run status = %q, want SUCCESS", st)
		}
		recs := runCSVRecords(t, runCSVBody(t, runOneMail(t, s)))
		if got, want := runCSVRunIDs(recs), runIDStr(cloud, nas); !runSameStrings(got, want) {
			t.Errorf("CSV run IDs = %v, want %v", got, want)
		}
		if len(recs) < 3 || recs[2][4] != "nas" {
			t.Errorf("second data row target = %v, want nas", recs)
		}
	})
}
