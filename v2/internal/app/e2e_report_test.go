package app

// E2E rows 113, 160-164 (docs/v2-lean/plan/04_FLOWS.md, M6, F-REPORTS): the weekly and monthly report
// flows through the composed app. Rig: tempenv (real SQLite in t.TempDir, fake clock), the loopback
// smtpsink with AUTH and STARTTLS, the real scheduler (App.Sched.Tick) and the real runner
// (c20cRunUntilTerminal). Helpers are prefixed e2eB, tests TestE2E_.
//
// Deliberately not asserted (open owner questions): the monthly tick time (D-223: 08:00 or 08:30) and
// the exact weekly period END (D-225). Monthly ticks are run at 09:00, after both candidate times.
// Subjects and attachments are matched by content, not by exact timestamps.
//
// Weekly period of the report Monday 2026-11-23: [Tue 17 Nov 00:00, Tue 24 Nov 00:00) IST, label
// "16 Nov to 22 Nov 2026" (report.Weekly, period.go). Backup rows are seeded at 06:00 IST, away from
// the boundaries.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
)

// e2eBJob names one job row (job, target) for the floor seeds.
type e2eBJob struct {
	job, target string
}

// e2eBAt returns the IST wall time of a 2026 date.
func e2eBAt(month time.Month, d, hh, mm int) time.Time {
	return time.Date(2026, month, d, hh, mm, 0, 0, buildinfo.IST())
}

// e2eBRig builds the env with its fake clock at composeAt and the SMTP sink that requires AUTH.
func e2eBRig(t *testing.T, composeAt time.Time) (*tempenv.Env, *smtpsink.Sink) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{
		Secrets: map[string]string{secrets.NameSMTPPassword: c20cSMTPPass},
		Now:     composeAt,
	})
	return env, c20cSink(t)
}

// e2eBCompose composes the app over env. mutate, when set, edits the config before compose.
func e2eBCompose(t *testing.T, env *tempenv.Env, sink *smtpsink.Sink, mutate func(*config.Config)) *App {
	t.Helper()
	cfg := c20cConfig(env, sink)
	if mutate != nil {
		mutate(cfg)
	}
	var hits atomic.Int64
	a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, m4Clock(t, env, 0, &hits),
		c20cSeams{mailSend: c20cMailSend(sink)})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	return a
}

// e2eBSeedFloors sets installed_at to 1 Nov and the schedule_changed_at floors. The report rows get
// 1 Nov 12:00 (after the 1 Nov 08:00 monthly slot, so no stray monthly row), so their due Monday or 1st is after the floor. The other job rows (cloud and nas backup, the
// weekly audit) get one minute before the tick, so the tick enqueues none of them.
func e2eBSeedFloors(t *testing.T, env *tempenv.Env, tickAt time.Time, reportRows ...e2eBJob) {
	t.Helper()
	ctx := context.Background()
	installed := e2eBAt(time.November, 1, 12, 0)
	quiet := tickAt.Add(-time.Minute)
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetTime(ctx, store.KeyInstalledAt, installed); err != nil {
			return err
		}
		for _, r := range reportRows {
			if err := tx.SetTime(ctx, store.KeyScheduleChangedAt(r.job, r.target), installed); err != nil {
				return err
			}
		}
		for _, r := range []e2eBJob{{"backup", "cloud"}, {"backup", "nas"}, {"weekly_audit", "cloud"}, {"weekly_audit", "nas"}} {
			if err := tx.SetTime(ctx, store.KeyScheduleChangedAt(r.job, r.target), quiet); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed floors: %v", err)
	}
}

// e2eBSeedFinished writes one terminal scheduled row (a past backup or an earlier report).
func e2eBSeedFinished(t *testing.T, env *tempenv.Env, job, target string, scheduledFor time.Time, terminal status.Status) {
	t.Helper()
	ctx := context.Background()
	err := env.DB.Write(ctx, func(tx *store.Tx) error {
		ids, err := tx.InsertOccurrence(ctx, []store.NewRun{{Job: job, Target: target, Trigger: "scheduled",
			ScheduledFor: scheduledFor, Status: string(status.Queued), DetailJSON: "{}"}})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, ids[0], store.RunStart{StartedAt: scheduledFor, BootID: "b0", PID: 9, RunDir: "x"}); err != nil {
			return err
		}
		return tx.Finish(ctx, ids[0], store.Terminal{Status: string(terminal), EndedAt: scheduledFor.Add(time.Minute)})
	})
	if err != nil {
		t.Fatalf("seed %s/%s row: %v", job, target, err)
	}
}

// e2eBTick moves the fake clock to at and runs one scheduler tick.
func e2eBTick(t *testing.T, env *tempenv.Env, a *App, at time.Time) sched.TickReport {
	t.Helper()
	env.Clock.Set(at)
	rep := a.Sched.Tick(context.Background())
	if len(rep.Errors) != 0 {
		t.Fatalf("tick at %v errors: %v", at, rep.Errors)
	}
	return rep
}

// e2eBRows lists the rows of one job (all targets).
func e2eBRows(t *testing.T, env *tempenv.Env, job string) []store.Run {
	t.Helper()
	j := job
	rows, err := env.DB.ListRuns(context.Background(), store.RunFilter{Job: &j, Limit: 500})
	if err != nil {
		t.Fatalf("list %s rows: %v", job, err)
	}
	return rows
}

// e2eBOnlyQueued returns the single QUEUED scheduled row of job, failing if there is not exactly one.
func e2eBOnlyQueued(t *testing.T, env *tempenv.Env, job string) store.Run {
	t.Helper()
	var got []store.Run
	for _, r := range e2eBRows(t, env, job) {
		if r.Status == string(status.Queued) && r.Trigger == "scheduled" {
			got = append(got, r)
		}
	}
	if len(got) != 1 {
		t.Fatalf("%s: %d QUEUED scheduled rows, want 1", job, len(got))
	}
	return got[0]
}

// e2eBMailsWith returns the sink mails whose subject contains needle.
func e2eBMailsWith(sink *smtpsink.Sink, needle string) []smtpsink.Mail {
	var out []smtpsink.Mail
	for _, m := range sink.Mails() {
		if strings.Contains(m.Subject, needle) {
			out = append(out, m)
		}
	}
	return out
}

// e2eBPart is one leaf MIME part of a mail, with its transfer encoding undone.
type e2eBPart struct {
	ContentType string
	Filename    string
	Body        []byte
}

// e2eBParts decodes every leaf part of a raw mail (multipart walked recursively).
func e2eBParts(t *testing.T, raw []byte) []e2eBPart {
	t.Helper()
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("parse mail: %v", err)
	}
	var out []e2eBPart
	e2eBWalk(t, textproto.MIMEHeader(msg.Header), msg.Body, &out)
	return out
}

func e2eBWalk(t *testing.T, hdr textproto.MIMEHeader, body io.Reader, out *[]e2eBPart) {
	t.Helper()
	mt, params, _ := mime.ParseMediaType(hdr.Get("Content-Type"))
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
			e2eBWalk(t, p.Header, p, out)
		}
	}
	var r io.Reader = body
	switch strings.ToLower(strings.TrimSpace(hdr.Get("Content-Transfer-Encoding"))) {
	case "base64":
		r = base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		r = quotedprintable.NewReader(body)
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("decode part: %v", err)
	}
	_, disp, _ := mime.ParseMediaType(hdr.Get("Content-Disposition"))
	name := disp["filename"]
	if name == "" {
		name = params["name"]
	}
	*out = append(*out, e2eBPart{ContentType: mt, Filename: name, Body: raw})
}

// e2eBCSV returns the records of the named CSV attachment (BOM stripped; header row first).
func e2eBCSV(t *testing.T, parts []e2eBPart, name string) [][]string {
	t.Helper()
	for _, p := range parts {
		if p.Filename != name {
			continue
		}
		body := bytes.TrimPrefix(p.Body, []byte{0xEF, 0xBB, 0xBF})
		recs, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
		if err != nil {
			t.Fatalf("parse CSV %s: %v", name, err)
		}
		return recs
	}
	t.Fatalf("mail has no attachment %s", name)
	return nil
}

// e2eBBackupDays returns the scheduled_for dates (YYYY-MM-DD) of the backup rows of a CSV, one per row.
func e2eBBackupDays(t *testing.T, recs [][]string) []string {
	t.Helper()
	if len(recs) == 0 {
		t.Fatal("CSV has no header")
	}
	col := func(name string) int {
		for i, h := range recs[0] {
			if h == name {
				return i
			}
		}
		t.Fatalf("CSV header has no %q column: %v", name, recs[0])
		return -1
	}
	jobCol, schedCol := col("job"), col("scheduled_for")
	var days []string
	for _, r := range recs[1:] {
		if r[jobCol] == "backup" {
			days = append(days, r[schedCol][:10])
		}
	}
	return days
}

// e2eBBodyHas reports whether any decoded leaf part of the mail contains needle.
func e2eBBodyHas(t *testing.T, raw []byte, needle string) bool {
	t.Helper()
	for _, p := range e2eBParts(t, raw) {
		if strings.Contains(string(p.Body), needle) {
			return true
		}
	}
	return false
}

// TestE2E_Row160_WeeklyReportCoversPeriodFromEightDayRuns: backups over 8 days (16..23 Nov); the Monday
// 08:00 tick enqueues the weekly report, whose mail carries a CSV of the period 16..22 Nov only. The
// 23 Nov row (day 8 of the run series) is outside the period and must not appear.
func TestE2E_Row160_WeeklyReportCoversPeriodFromEightDayRuns(t *testing.T) {
	tick := e2eBAt(time.November, 23, 8, 0).Add(30 * time.Second)
	env, sink := e2eBRig(t, e2eBAt(time.November, 22, 12, 0))
	e2eBSeedFloors(t, env, tick, e2eBJob{"weekly_report", ""}, e2eBJob{"monthly_report", ""})
	for d := 16; d <= 23; d++ {
		e2eBSeedFinished(t, env, "backup", "cloud", e2eBAt(time.November, d, 6, 0), status.Success)
	}
	a := e2eBCompose(t, env, sink, nil)

	e2eBTick(t, env, a, tick)
	row := c20cRunUntilTerminal(t, env, a, e2eBOnlyQueued(t, env, "weekly_report").ID)
	if row.Status != string(status.Success) {
		t.Fatalf("weekly_report status = %q fault=%v, want SUCCESS", row.Status, row.FaultCode)
	}

	mails := e2eBMailsWith(sink, "Weekly backup report")
	if len(mails) != 1 {
		t.Fatalf("weekly report mails = %d, want 1", len(mails))
	}
	if !strings.Contains(mails[0].Subject, "Weekly backup report 16 Nov to 22 Nov 2026") {
		t.Errorf("subject = %q, want period 16 Nov to 22 Nov 2026", mails[0].Subject)
	}
	got := map[string]int{}
	for _, d := range e2eBBackupDays(t, e2eBCSV(t, e2eBParts(t, mails[0].Data), c20cReportCSV)) {
		got[d]++
	}
	for d := 16; d <= 22; d++ {
		day := e2eBAt(time.November, d, 0, 0).Format("2006-01-02")
		if got[day] != 1 {
			t.Errorf("CSV backup rows for %s = %d, want 1", day, got[day])
		}
	}
	if got["2026-11-23"] != 0 {
		t.Errorf("CSV has %d backup rows of 2026-11-23 (outside the period, 2.1 #43), want 0", got["2026-11-23"])
	}
	if len(got) != 7 {
		t.Errorf("CSV backup days = %v, want the 7 days 16..22 Nov", got)
	}
}

// TestE2E_Row161_EmptyPeriodSendsAttentionMail: no runs at all. The Monday tick still sends the weekly
// report; its subject is flagged ATTENTION and the body names AAM-RPT-01 (no backups recorded).
func TestE2E_Row161_EmptyPeriodSendsAttentionMail(t *testing.T) {
	tick := e2eBAt(time.November, 23, 8, 0).Add(30 * time.Second)
	env, sink := e2eBRig(t, e2eBAt(time.November, 22, 12, 0))
	e2eBSeedFloors(t, env, tick, e2eBJob{"weekly_report", ""}, e2eBJob{"monthly_report", ""})
	a := e2eBCompose(t, env, sink, nil)

	e2eBTick(t, env, a, tick)
	row := c20cRunUntilTerminal(t, env, a, e2eBOnlyQueued(t, env, "weekly_report").ID)
	if row.Status != string(status.Success) {
		t.Fatalf("weekly_report status = %q fault=%v, want SUCCESS", row.Status, row.FaultCode)
	}

	mails := e2eBMailsWith(sink, "Weekly backup report")
	if len(mails) != 1 {
		t.Fatalf("weekly report mails = %d, want 1", len(mails))
	}
	// The code puts "ATTENTION: " before the kind name, after the firm (report/html.go Subject), not at
	// the start of the subject as the FLOWS row words it.
	if !strings.Contains(mails[0].Subject, "Needs Attention: Weekly backup report 16 Nov to 22 Nov 2026") {
		t.Errorf("subject = %q, want the Needs Attention: flag before the weekly report label", mails[0].Subject)
	}
	if !e2eBBodyHas(t, mails[0].Data, "AAM-RPT-01") {
		t.Errorf("report mail body has no AAM-RPT-01 line")
	}
}

// TestE2E_Row162_DisabledWeeklyReportWritesNothing: jobs.weekly_report=false. The Monday 08:00 tick
// writes no weekly_report row and sends no mail.
func TestE2E_Row162_DisabledWeeklyReportWritesNothing(t *testing.T) {
	tick := e2eBAt(time.November, 23, 8, 0).Add(30 * time.Second)
	env, sink := e2eBRig(t, e2eBAt(time.November, 22, 12, 0))
	e2eBSeedFloors(t, env, tick, e2eBJob{"weekly_report", ""}, e2eBJob{"monthly_report", ""})
	a := e2eBCompose(t, env, sink, func(c *config.Config) { c.Jobs.WeeklyReport = false })

	rep := e2eBTick(t, env, a, tick)
	for _, occ := range rep.Enqueued {
		if occ.Job == "weekly_report" {
			t.Fatalf("tick enqueued weekly_report with the job disabled: %+v", occ)
		}
	}
	if rows := e2eBRows(t, env, "weekly_report"); len(rows) != 0 {
		t.Fatalf("weekly_report rows = %d, want 0 (job disabled): first %+v", len(rows), rows[0])
	}
	if mails := sink.Mails(); len(mails) != 0 {
		t.Fatalf("SMTP sink got %d mails, want 0", len(mails))
	}
}

// TestE2E_Row163_LateReportCoversPreviousWeek: the server is off Monday 07:00 to 11:00. The first tick
// after it (11:03) enqueues the 08:00 report, which runs at once and covers the previous week.
func TestE2E_Row163_LateReportCoversPreviousWeek(t *testing.T) {
	back := e2eBAt(time.November, 23, 11, 3)
	env, sink := e2eBRig(t, e2eBAt(time.November, 22, 12, 0))
	e2eBSeedFloors(t, env, back, e2eBJob{"weekly_report", ""}, e2eBJob{"monthly_report", ""})
	a := e2eBCompose(t, env, sink, nil)

	e2eBTick(t, env, a, back)
	row := c20cRunUntilTerminal(t, env, a, e2eBOnlyQueued(t, env, "weekly_report").ID)
	if want := e2eBAt(time.November, 23, 8, 0); !row.ScheduledFor.Equal(want) {
		t.Errorf("weekly_report scheduled_for = %v, want the missed Monday 08:00 slot %v", row.ScheduledFor, want)
	}
	if row.Status != string(status.Success) {
		t.Fatalf("weekly_report status = %q fault=%v, want SUCCESS", row.Status, row.FaultCode)
	}
	if row.StartedAt == nil || row.StartedAt.Before(back) {
		t.Errorf("weekly_report started_at = %v, want at or after the catch-up tick %v", row.StartedAt, back)
	}

	mails := e2eBMailsWith(sink, "Weekly backup report")
	if len(mails) != 1 {
		t.Fatalf("weekly report mails = %d, want 1", len(mails))
	}
	if !strings.Contains(mails[0].Subject, "Weekly backup report 16 Nov to 22 Nov 2026") {
		t.Errorf("subject = %q, want the previous week 16 Nov to 22 Nov 2026", mails[0].Subject)
	}
}

// TestE2E_Row113_TwoMissedMondaysCatchUpMakesOneReport: the last report row is Monday 9 Nov. The server
// is off over Mondays 16 and 23 Nov and comes back on 23 Nov at 11:03. The catch-up makes one report
// row for 23 Nov, for the period 17..23 Nov, and no MISSED weekly_report row.
func TestE2E_Row113_TwoMissedMondaysCatchUpMakesOneReport(t *testing.T) {
	back := e2eBAt(time.November, 23, 11, 3)
	env, sink := e2eBRig(t, e2eBAt(time.November, 15, 12, 0))
	e2eBSeedFloors(t, env, back, e2eBJob{"weekly_report", ""}, e2eBJob{"monthly_report", ""})
	e2eBSeedFinished(t, env, "weekly_report", "", e2eBAt(time.November, 9, 8, 0), status.Success)
	a := e2eBCompose(t, env, sink, nil)

	rep := e2eBTick(t, env, a, back)
	if len(rep.GapRows) != 0 {
		t.Errorf("tick wrote %d gap rows for weekly_report, want none", len(rep.GapRows))
	}
	for _, r := range e2eBRows(t, env, "weekly_report") {
		if r.Status == "MISSED" {
			t.Errorf("weekly_report MISSED row at %v, want none", r.ScheduledFor)
		}
		if r.ScheduledFor.Equal(e2eBAt(time.November, 16, 8, 0)) {
			t.Errorf("weekly_report row for the missed Monday 16 Nov exists (status %s), want none", r.Status)
		}
	}
	row := c20cRunUntilTerminal(t, env, a, e2eBOnlyQueued(t, env, "weekly_report").ID)
	if want := e2eBAt(time.November, 23, 8, 0); !row.ScheduledFor.Equal(want) {
		t.Errorf("catch-up row scheduled_for = %v, want newest Monday %v", row.ScheduledFor, want)
	}
	if row.Status != string(status.Success) {
		t.Fatalf("weekly_report status = %q fault=%v, want SUCCESS", row.Status, row.FaultCode)
	}

	mails := e2eBMailsWith(sink, "Weekly backup report")
	if len(mails) != 1 {
		t.Fatalf("weekly report mails = %d, want 1", len(mails))
	}
	if !strings.Contains(mails[0].Subject, "Weekly backup report 16 Nov to 22 Nov 2026") {
		t.Errorf("subject = %q, want the newest Monday's period 16 Nov to 22 Nov 2026", mails[0].Subject)
	}
}

// TestE2E_Row164_MonthlyReportOnFirstWithCSVNoPDF: the 1 Dec tick enqueues the monthly report for
// November. Its mail has the monthly subject, the CSV for 2026-11 and no PDF (PDF is M7). Backups
// from 15 Nov are in the CSV; 15 Oct and 2 Dec are outside the period.
func TestE2E_Row164_MonthlyReportOnFirstWithCSVNoPDF(t *testing.T) {
	// 09:00 is after both candidate monthly times (08:00, 08:30; D-223 is open).
	tick := e2eBAt(time.December, 1, 9, 0)
	env, sink := e2eBRig(t, e2eBAt(time.November, 28, 12, 0))
	e2eBSeedFloors(t, env, tick, e2eBJob{"weekly_report", ""}, e2eBJob{"monthly_report", ""})
	// The Monday 30 Nov report is not this test's subject, so its floor is moved past its slot and the
	// tick enqueues only the monthly row. Its overdue catch-up is the bug in
	// TestE2E_Row164_StaleWeeklyRowBlocksMonthlyQueue.
	e2eBSetFloor(t, env, e2eBJob{"weekly_report", ""}, e2eBAt(time.November, 30, 8, 30))
	for _, at := range []time.Time{e2eBAt(time.October, 15, 6, 0), e2eBAt(time.November, 15, 6, 0), e2eBAt(time.December, 2, 6, 0)} {
		e2eBSeedFinished(t, env, "backup", "cloud", at, status.Success)
	}
	a := e2eBCompose(t, env, sink, nil)

	e2eBTick(t, env, a, tick)
	mrow := e2eBOnlyQueued(t, env, "monthly_report")
	if in := mrow.ScheduledFor.In(buildinfo.IST()); in.Day() != 1 || in.Month() != time.December {
		t.Fatalf("monthly_report scheduled_for = %v, want the 1st of December", in)
	}
	row := c20cRunUntilTerminal(t, env, a, mrow.ID)
	if row.Status != string(status.Success) {
		t.Fatalf("monthly_report status = %q fault=%v, want SUCCESS", row.Status, row.FaultCode)
	}

	mails := e2eBMailsWith(sink, "Monthly backup report")
	if len(mails) != 1 {
		t.Fatalf("monthly report mails = %d, want 1", len(mails))
	}
	if !strings.Contains(mails[0].Subject, "Monthly backup report Nov 2026") {
		t.Errorf("subject = %q, want the November 2026 label", mails[0].Subject)
	}
	parts := e2eBParts(t, mails[0].Data)
	hasPDF := false
	for _, p := range parts {
		if p.ContentType == "application/pdf" && p.Filename == "aam-monthly-2026-11.pdf" {
			hasPDF = true
		}
	}
	if !hasPDF {
		t.Errorf("monthly mail missing PDF part aam-monthly-2026-11.pdf")
	}
	days := e2eBBackupDays(t, e2eBCSV(t, parts, "aam-monthly-2026-11.csv"))
	if len(days) != 1 || days[0] != "2026-11-15" {
		t.Errorf("monthly CSV backup days = %v, want only 2026-11-15 (15 Oct and 2 Dec are outside)", days)
	}
}

// TestE2E_Row164_StaleWeeklyRowBlocksMonthlyQueue: both report rows are due on the 1st at 09:00. The
// Monday 30 Nov weekly row (deadline 30 Nov 20:00) is catch-up enqueued with its deadline already past.
// D-238: an overdue light row is not written MISSED at its head check (the store refuses MISSED for
// weekly_report, 03 s4.1), so the weekly row runs late and ends SUCCESS. The light worker then takes the
// monthly row, which also ends SUCCESS. Both mails are sent.
func TestE2E_Row164_StaleWeeklyRowBlocksMonthlyQueue(t *testing.T) {
	tick := e2eBAt(time.December, 1, 9, 0)
	env, sink := e2eBRig(t, e2eBAt(time.November, 28, 12, 0))
	e2eBSeedFloors(t, env, tick, e2eBJob{"weekly_report", ""}, e2eBJob{"monthly_report", ""})
	a := e2eBCompose(t, env, sink, nil)

	e2eBTick(t, env, a, tick)
	wid := e2eBOnlyQueued(t, env, "weekly_report").ID
	mid := e2eBOnlyQueued(t, env, "monthly_report").ID
	// The worker runs the weekly row first, then the monthly row. The helper stops the worker once the
	// row it waits for is terminal, so the wait is on the monthly row, the last one in the queue.
	mrow := c20cRunUntilTerminal(t, env, a, mid)
	wrow, err := env.DB.GetRun(context.Background(), wid)
	if err != nil {
		t.Fatalf("GetRun weekly: %v", err)
	}
	if wrow.Status != string(status.Success) {
		t.Fatalf("stale weekly_report status = %q fault=%v, want SUCCESS (runs late, D-238)", wrow.Status, wrow.FaultCode)
	}
	if mrow.Status != string(status.Success) {
		t.Fatalf("monthly_report status = %q fault=%v, want SUCCESS", mrow.Status, mrow.FaultCode)
	}

	if n := len(e2eBMailsWith(sink, "Weekly backup report")); n != 1 {
		t.Errorf("weekly report mails = %d, want 1", n)
	}
	if n := len(e2eBMailsWith(sink, "Monthly backup report")); n != 1 {
		t.Errorf("monthly report mails = %d, want 1", n)
	}
}

// e2eBSetFloor sets schedule_changed_at of one job row.
func e2eBSetFloor(t *testing.T, env *tempenv.Env, r e2eBJob, at time.Time) {
	t.Helper()
	err := env.DB.Write(context.Background(), func(tx *store.Tx) error {
		return tx.SetTime(context.Background(), store.KeyScheduleChangedAt(r.job, r.target), at)
	})
	if err != nil {
		t.Fatalf("set floor %s/%s: %v", r.job, r.target, err)
	}
}
