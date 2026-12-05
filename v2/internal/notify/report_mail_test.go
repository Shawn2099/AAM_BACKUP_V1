package notify

// M6-C14 test writer file: report mail (HTML body, CSV attachment, attachment naming, recipients,
// class mail skipped). Sources: spec 14 s3 (SendReport, ReportMail), s6.9 (recipients), s6.15, s13;
// spec 15 s13 (MAIL-013 lives in mail/attach_test.go); spec 16 s6.6-s6.8 (subject, HTML, CSV name);
// spec 03 s7.1 (kinds, subjects, audiences).
//
// ID NOTE (collision, decision for Opus): M6.md lists NTF-041..045 for M6-C14. In spec 14 s13 those
// IDs are the LOCKED-FILES rules (NTF-041 rule a, NTF-042 rule b, NTF-043 key hash, NTF-044 cap,
// NTF-045 closes on file_copied), and the spec row for report mail is NTF-048 "SendReport with CSV
// attachment" and NTF-052 "class mail skipped". notify/locked_test.go already uses TestNTF048_* and
// TestNTF052_* for the locked rules. This file follows the M6.md IDs as instructed, so the test
// names below are TestNTF041_* .. TestNTF045_*. Each test says which spec-13 row it covers in its
// comment: NTF-041..044 cover the report-mail scope of spec row NTF-048; NTF-045 covers spec row NTF-052.
//
// Layer note (paths/imports_test.go l3Order): notify (order 1) must NOT import report (order 2).
// report (order 2) may import notify, because report calls notify.SendReport (16 s3). So this test
// takes the already-rendered subject, HTML and CSV bytes and never imports report.
//
// Package notify (internal test): the compile-only stub block at the bottom declares
// ComposeReportMail and ReportAttachmentName in this package. The rig and helpers are prefixed rpm
// and do not reuse helpers_ntf_test.go (package notify_test, not reachable from here).

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/mail"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
)

const (
	rpmWeeklyID   = "2026-11-23" // report Monday, 16 s6.1
	rpmMonthlyID  = "2026-11"    // 16 s6.1
	rpmMarker     = "AAM-RPM-BODY-MARK"
	rpmSubject    = "[AAM Backup REPORT] Firm - Weekly backup report 2026-11-23..2026-11-30"
	rpmWeeklyName = "aam-weekly-2026-11-23.csv"
)

// rpmHTML is the already-rendered report body (16 s6.7). The marker is plain ASCII so it survives any
// transfer encoding the mail library picks.
var rpmHTML = "<!doctype html><html><body><p>" + rpmMarker + "</p></body></html>"

// rpmCSV is a small rendered CSV with the UTF-8 BOM and CRLF line ends of 16 s6.8.
var rpmCSV = []byte("\xEF\xBB\xBFrun_id,date,job,target\r\n1,2026-11-23,backup,cloud\r\n")

// rpmEventLog discards Event Log writes.
type rpmEventLog struct{}

func (rpmEventLog) Info(int, string) error    { return nil }
func (rpmEventLog) Warning(int, string) error { return nil }
func (rpmEventLog) Error(int, string) error   { return nil }

// rpmRig is a real Notifier whose mail goes through mail.SendWith to a loopback SMTP sink.
type rpmRig struct {
	N     *Notifier
	Env   *tempenv.Env
	Sink  *smtpsink.Sink
	Sends *int32
}

func newRpmRig(t *testing.T, alerts, reports []string) *rpmRig {
	t.Helper()
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: "alerts@example.test", AuthPass: "app-password"})
	env := tempenv.New(t, tempenv.Options{})
	host, port := sink.Addr()
	cfg := config.Default()
	cfg.FirmName = "Firm"
	cfg.Notifications.SMTPHost = host
	cfg.Notifications.SMTPPort = port
	cfg.Notifications.SMTPUsername = "alerts@example.test"
	cfg.Notifications.Sender = "alerts@example.test"
	cfg.Notifications.Alerts = alerts
	cfg.Notifications.Reports = reports
	cfg.Dashboard.PublicURL = "https://aam.example.test:8443/"
	var sends int32
	n := New(Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "app-password"}, nil },
		Send: func(ctx context.Context, s mail.Settings, password string, m mail.Mail) mail.Result {
			atomic.AddInt32(&sends, 1)
			s.RootCAs = sink.CA()
			return mail.SendWith(ctx, s, password, m, mail.Options{
				Backoff:  []time.Duration{time.Millisecond},
				Attempts: 1,
				Timeout:  2 * time.Second,
			})
		},
		EventLog: rpmEventLog{},
		Protect:  func(b []byte) ([]byte, error) { return append([]byte("DPAPI:"), b...), nil },
		Paths:    env.Paths,
		Now:      env.Clock.Now,
	})
	return &rpmRig{N: n, Env: env, Sink: sink, Sends: &sends}
}

// rpmReport is the weekly report payload built the way report (16 s6.10 step 4) will build it.
func rpmReport(subject string, csv []byte) ReportMail {
	return ComposeReportMail("weekly", rpmWeeklyID, subject, rpmHTML, "", csv, 0)
}

// rpmLeaf is one non-multipart part of a captured mail.
type rpmLeaf struct {
	Name      string
	MediaType string
	Data      []byte
}

// rpmLeaves parses a raw captured mail and returns every leaf part, decoding base64 and
// quoted-printable and recursing into nested multipart parts.
func rpmLeaves(t *testing.T, raw []byte) []rpmLeaf {
	t.Helper()
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("read captured mail: %v", err)
	}
	var out []rpmLeaf
	rpmWalk(t, msg.Header.Get("Content-Type"), msg.Header.Get("Content-Transfer-Encoding"), msg.Header.Get("Content-Disposition"), msg.Body, &out)
	return out
}

func rpmWalk(t *testing.T, contentType, cte, disposition string, body io.Reader, out *[]rpmLeaf) {
	t.Helper()
	mt, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatalf("content type %q: %v", contentType, err)
	}
	if strings.HasPrefix(mt, "multipart/") {
		mr := multipart.NewReader(body, params["boundary"])
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Fatalf("multipart read: %v", err)
			}
			rpmWalk(t, p.Header.Get("Content-Type"), p.Header.Get("Content-Transfer-Encoding"), p.Header.Get("Content-Disposition"), p, out)
		}
	}
	name := ""
	if disposition != "" {
		if _, dp, err := mime.ParseMediaType(disposition); err == nil {
			name = dp["filename"]
		}
	}
	if name == "" {
		name = params["name"]
	}
	*out = append(*out, rpmLeaf{Name: name, MediaType: mt, Data: rpmDecode(t, cte, body)})
}

func rpmDecode(t *testing.T, cte string, r io.Reader) []byte {
	t.Helper()
	var rd io.Reader = r
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "base64":
		rd = base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		rd = quotedprintable.NewReader(r)
	}
	b, err := io.ReadAll(rd)
	if err != nil {
		t.Fatalf("decode part: %v", err)
	}
	return b
}

// rpmInsertRun inserts a terminal run row for job with no target (report and maintenance rows, 14 s6.2
// step 0 ER-10) and the given fault code, and returns it re-read.
var rpmSeq int64

func rpmInsertRun(t *testing.T, env *tempenv.Env, status, reason, job string, code *string) store.Run {
	t.Helper()
	ctx := context.Background()
	seq := atomic.AddInt64(&rpmSeq, 1)
	r := store.NewRun{
		Job:          job,
		Target:       "",
		FY:           "",
		PassOrder:    1,
		Trigger:      "scheduled",
		ScheduledFor: env.Clock.Now().Add(time.Duration(seq) * time.Second),
		Status:       status,
		StatusReason: &reason,
		AppVersion:   "2.0.0",
		FaultCode:    code,
	}
	var id int64
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, r)
		return err
	}); err != nil {
		t.Fatalf("InsertRun: %v", err)
	}
	run, err := env.DB.GetRun(ctx, id)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	return run
}

// rpmNonEventLogRows counts notification rows that are mails or other notifications (EVENTLOG rows are
// the per-run Event Log marker, 03 s3.5, and are not mail).
func rpmNonEventLogRows(t *testing.T, env *tempenv.Env) int {
	t.Helper()
	rows, err := env.DB.ListNotifications(context.Background(), 500)
	if err != nil {
		t.Fatalf("ListNotifications: %v", err)
	}
	n := 0
	for _, r := range rows {
		if r.Kind != "EVENTLOG" {
			n++
		}
	}
	return n
}

// ---------------------------------------------------------------------------------------------
// NTF-041: report mail has the rendered HTML as its body and goes to the reports audience.
// Spec row NTF-048 (report scope). Red on the stub: ComposeReportMail returns no HTML and no subject.
// ---------------------------------------------------------------------------------------------

func TestNTF041_ReportMailCarriesHTMLBody(t *testing.T) {
	rig := newRpmRig(t, []string{"ops@example.test"}, []string{"reports@example.test"})
	res, err := rig.N.SendReport(context.Background(), rpmReport(rpmSubject, rpmCSV))
	if err != nil {
		t.Fatalf("SendReport: %v", err)
	}
	if res.Outcome != string(mail.SENT) {
		t.Fatalf("SendReport outcome = %q (err %q), want SENT", res.Outcome, res.Err)
	}
	mails := rig.Sink.Mails()
	if len(mails) != 1 {
		t.Fatalf("sink captured %d mails, want 1", len(mails))
	}
	if mails[0].Subject != rpmSubject {
		t.Errorf("subject = %q, want %q", mails[0].Subject, rpmSubject)
	}
	if len(mails[0].To) != 1 || !strings.EqualFold(mails[0].To[0], "reports@example.test") {
		t.Errorf("To = %q, want only the reports audience", mails[0].To)
	}
	found := false
	for _, leaf := range rpmLeaves(t, mails[0].Data) {
		if leaf.Name == "" && strings.HasPrefix(leaf.MediaType, "text/html") && strings.Contains(string(leaf.Data), rpmMarker) {
			found = true
		}
	}
	if !found {
		t.Errorf("no text/html body part carrying the rendered report HTML")
	}
}

// ---------------------------------------------------------------------------------------------
// NTF-042: the CSV is attached as one part with its file name, media type text/csv and identical bytes.
// Spec row NTF-048 ("SendReport with CSV attachment"). Red on the stub: the attachment list is empty.
// ---------------------------------------------------------------------------------------------

func TestNTF042_ReportCSVAttachedBytesEqual(t *testing.T) {
	m := rpmReport(rpmSubject, rpmCSV)
	if len(m.Attachments) != 1 {
		t.Fatalf("ComposeReportMail attachments = %d, want 1", len(m.Attachments))
	}
	if !strings.HasPrefix(m.Attachments[0].ContentType, "text/csv") {
		t.Errorf("attachment content type = %q, want text/csv", m.Attachments[0].ContentType)
	}
	if !bytes.Equal(m.Attachments[0].Data, rpmCSV) {
		t.Errorf("attachment data differs from the rendered CSV")
	}

	rig := newRpmRig(t, []string{"ops@example.test"}, []string{"reports@example.test"})
	res, err := rig.N.SendReport(context.Background(), m)
	if err != nil {
		t.Fatalf("SendReport: %v", err)
	}
	if res.Outcome != string(mail.SENT) {
		t.Fatalf("SendReport outcome = %q (err %q), want SENT", res.Outcome, res.Err)
	}
	mails := rig.Sink.Mails()
	if len(mails) != 1 {
		t.Fatalf("sink captured %d mails, want 1", len(mails))
	}
	var got *rpmLeaf
	for _, leaf := range rpmLeaves(t, mails[0].Data) {
		if leaf.Name == rpmWeeklyName {
			got = &leaf
		}
	}
	if got == nil {
		t.Fatalf("no attachment named %q in the captured mail", rpmWeeklyName)
	}
	if !strings.HasPrefix(got.MediaType, "text/csv") {
		t.Errorf("sink attachment media type = %q, want text/csv", got.MediaType)
	}
	if !bytes.Equal(got.Data, rpmCSV) {
		t.Errorf("sink attachment bytes differ: got %d bytes, want %d", len(got.Data), len(rpmCSV))
	}
}

// ---------------------------------------------------------------------------------------------
// NTF-043: attachment naming is aam-<kind>-<Period.ID>.csv (16 s6.8), for weekly and monthly.
// Spec row NTF-048 (report scope). Red on the stub: names are empty.
// ---------------------------------------------------------------------------------------------

func TestNTF043_ReportAttachmentNaming(t *testing.T) {
	cases := []struct {
		kind, id, want string
	}{
		{"weekly", rpmWeeklyID, "aam-weekly-2026-11-23.csv"},
		{"monthly", rpmMonthlyID, "aam-monthly-2026-11.csv"},
	}
	for _, c := range cases {
		if got := ReportAttachmentName(c.kind, c.id); got != c.want {
			t.Errorf("ReportAttachmentName(%q, %q) = %q, want %q", c.kind, c.id, got, c.want)
		}
		m := ComposeReportMail(c.kind, c.id, rpmSubject, rpmHTML, "", rpmCSV, 0)
		if len(m.Attachments) != 1 {
			t.Fatalf("%s: attachments = %d, want 1", c.kind, len(m.Attachments))
		}
		if m.Attachments[0].Name != c.want {
			t.Errorf("%s: attachment name = %q, want %q", c.kind, m.Attachments[0].Name, c.want)
		}
		if m.Subject != rpmSubject || m.HTML != rpmHTML {
			t.Errorf("%s: subject/HTML not carried through: subject %q", c.kind, m.Subject)
		}
	}
}

// ---------------------------------------------------------------------------------------------
// NTF-044: recipients are the reports audience, deduplicated case-insensitively (14 s6.9, 03 s7.1);
// an empty reports list falls back to alerts. Red on the stub: the report mail is not built.
// ---------------------------------------------------------------------------------------------

func TestNTF044_ReportRecipientsReportsAudienceDeduplicated(t *testing.T) {
	rig := newRpmRig(t, []string{"ops@example.test"}, []string{"Reports@example.test", "reports@example.test", " "})
	res, err := rig.N.SendReport(context.Background(), rpmReport(rpmSubject, rpmCSV))
	if err != nil {
		t.Fatalf("SendReport: %v", err)
	}
	if res.Outcome != string(mail.SENT) {
		t.Fatalf("SendReport outcome = %q (err %q), want SENT", res.Outcome, res.Err)
	}
	mails := rig.Sink.Mails()
	if len(mails) != 1 {
		t.Fatalf("sink captured %d mails, want 1", len(mails))
	}
	if len(mails[0].To) != 1 || !strings.EqualFold(mails[0].To[0], "reports@example.test") {
		t.Errorf("To = %q, want exactly one reports address (case-insensitive dedupe, blank dropped)", mails[0].To)
	}
	for _, to := range mails[0].To {
		if strings.EqualFold(to, "ops@example.test") {
			t.Errorf("alerts address %q received a report mail", to)
		}
	}
}

// NTF-044 fallback: reports empty -> the alerts list receives the report (03 s7.1).
func TestNTF044_ReportRecipientsFallBackToAlerts(t *testing.T) {
	rig := newRpmRig(t, []string{"ops@example.test"}, nil)
	res, err := rig.N.SendReport(context.Background(), rpmReport(rpmSubject, rpmCSV))
	if err != nil {
		t.Fatalf("SendReport: %v", err)
	}
	if res.Outcome != string(mail.SENT) {
		t.Fatalf("SendReport outcome = %q (err %q), want SENT", res.Outcome, res.Err)
	}
	mails := rig.Sink.Mails()
	if len(mails) != 1 || len(mails[0].To) != 1 || !strings.EqualFold(mails[0].To[0], "ops@example.test") {
		t.Fatalf("mails = %+v, want one mail to ops@example.test", mails)
	}
}

// ---------------------------------------------------------------------------------------------
// NTF-045: class mail is skipped. A mail-class fault (AAM-MAIL-01/02) never raises an incident
// and never mails; a report run that FAILED with AAM-MAIL-02 therefore raises nothing (14 s6.2
// step 5; spec row NTF-052 "class mail skipped, report run FAILED AAM-MAIL-02, no raise").
// The control proves the same path does mail for a non-mail fault, so the negative cannot pass
// vacuously. NOTE: this behaviour already exists in notify.go (lines near 383 and 468); the test is
// a guard and passes on the current code. Not red by design.
// ---------------------------------------------------------------------------------------------

func TestNTF045_ClassMailNeverRaisesAndReportRunRaisesNothing(t *testing.T) {
	ctx := context.Background()
	rig := newRpmRig(t, []string{"ops@example.test"}, []string{"reports@example.test"})

	if err := rig.N.Raise(ctx, Event{Code: faults.CodeMAIL02}); err != nil {
		t.Fatalf("Raise(AAM-MAIL-02): %v", err)
	}
	if got := rpmNonEventLogRows(t, rig.Env); got != 0 {
		t.Fatalf("Raise(AAM-MAIL-02) wrote %d notification rows, want 0", got)
	}

	code := faults.CodeMAIL02
	run := rpmInsertRun(t, rig.Env, "FAILED", "fault", "weekly_report", &code)
	if err := rig.N.OnRunEnd(ctx, run, RunEndInfo{}); err != nil {
		t.Fatalf("OnRunEnd(report run FAILED AAM-MAIL-02): %v", err)
	}
	if err := rig.N.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if got := atomic.LoadInt32(rig.Sends); got != 0 {
		t.Fatalf("report run FAILED AAM-MAIL-02 caused %d sends, want 0", got)
	}
	if got := rpmNonEventLogRows(t, rig.Env); got != 0 {
		t.Fatalf("report run FAILED AAM-MAIL-02 wrote %d notification rows, want 0 (no raise)", got)
	}

	// Control: a non-mail fault on the same report job does reach the mail path.
	sys := faults.CodeSYS13
	ctrlRun := rpmInsertRun(t, rig.Env, "FAILED", "fault", "weekly_report", &sys)
	if err := rig.N.OnRunEnd(ctx, ctrlRun, RunEndInfo{}); err != nil {
		t.Fatalf("OnRunEnd(control, AAM-SYS-13): %v", err)
	}
	if err := rig.N.Flush(ctx); err != nil {
		t.Fatalf("Flush (control): %v", err)
	}
	if got := atomic.LoadInt32(rig.Sends); got == 0 {
		t.Fatalf("control: a non-mail fault on weekly_report sent no mail; the negative above proves nothing")
	}
}

// ---------------------------------------------------------------------------------------------
// COMPILE-ONLY STUB (M6-C14-T). Declares the new symbols of notify/compose.go so this file compiles.
// Every stub returns zero values, so the tests above fail red. The code writer (M6-C14-C) DELETES
// EXACTLY THIS BLOCK, from the BEGIN marker to the END marker, when notify/compose.go is written.
// ---------------------------------------------------------------------------------------------
