package runner_test

// 2.1 wave 1, package N1: the wiring from the real runner to the real notifier for #57 (a finished row whose
// OnRunEnd never ran gets its incident from notify.SweepUnnotified) and #37 (a whole-drive row reports a locked
// file after three nights). What notify receives is what the run recorded, not hand-fed inputs.

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/report"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// killedNotifier forwards to the real notifier, but the first OnRunEnd is lost, as when the service is killed
// between the row's commit and OnRunEnd (terminal.go).
type killedNotifier struct {
	*notify.Notifier
	lost int
}

func (k *killedNotifier) OnRunEnd(ctx context.Context, run store.Run, info notify.RunEndInfo) error {
	if k.lost == 0 {
		k.lost++
		return nil
	}
	return k.Notifier.OnRunEnd(ctx, run, info)
}

var _ runner.Notifier = (*killedNotifier)(nil)
var _ notify.UnnotifiedSweeper = (*notify.Notifier)(nil)

// #57: a FAILED pass whose OnRunEnd was lost has no incident; after the restart, the sweep (which the runner
// calls at start and next to Flush) raises exactly one incident with the row's fault and run id, and one mail.
func TestN1Wiring_LostRunEndSweptAfterRestart(t *testing.T) {
	k := &killedNotifier{}
	g := newPipeRig(t, pipeOpts{notify: k, probe: unreadable})
	var sends atomic.Int32
	cfg := g.cfg
	cfg.Notifications.Alerts = []string{"alerts@example.test"}
	k.Notifier = notify.New(notify.Deps{
		DB:      g.env.DB,
		Config:  func() *config.Config { return cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "pw"}, nil },
		Send: func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
			sends.Add(1)
			return mail.Result{Outcome: mail.SENT, Attempts: 1}
		},
		EventLog: nopEventLog{},
		Paths:    g.env.Paths,
		Now:      g.env.Clock.Now,
	})
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnLocked("Ledger.xlsx"), lnStats(0, 1, 0)},
		hook: func() {
			for _, id := range g.vss.Listed() {
				g.vss.Drop(id)
			}
		}})
	g.tool.on("live_retry", pStep{exit: 3, log: []map[string]any{lnStats(0, 1, 0)}})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "FAILED", "fault", faults.CodeSRC01)
	if k.lost != 1 {
		t.Fatalf("the run end was not lost (%d)", k.lost)
	}
	if inc := openIncidents(t, g, "cloud"); len(inc) != 0 || sends.Load() != 0 {
		t.Fatalf("before the sweep: incidents %+v, mails %d", inc, sends.Load())
	}
	// Restart: the service starts the runner once the row has settled. Runner.Run sweeps at start (light
	// worker) and again next to Flush; the incident must come from there, not from a direct call.
	g.env.Clock.Advance(notify.SweepSettle)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = g.r.Run(ctx)
	}()
	var inc []store.Incident
	for wait := time.Now().Add(5 * time.Second); time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
		if inc = openIncidents(t, g, "cloud"); len(inc) > 0 && sends.Load() > 0 {
			break
		}
	}
	// Let the loop's second sweep (next to Flush) run too: it must not raise or mail again.
	time.Sleep(200 * time.Millisecond)
	cancel()
	<-done
	inc = openIncidents(t, g, "cloud")
	if len(inc) != 1 || inc[0].FaultCode != faults.CodeSRC01 || inc[0].FY != "FY26-27" || inc[0].LastRunID == nil || *inc[0].LastRunID != rows[0].ID {
		t.Fatalf("incidents = %+v", inc)
	}
	if sends.Load() != 1 {
		t.Fatalf("mails = %d, want 1", sends.Load())
	}
	if !strings.Contains(g.row(rows[0].ID).DetailJSON, `"notified":true`) {
		t.Fatalf("row not marked notified: %s", g.row(rows[0].ID).DetailJSON)
	}
	if n, err := k.Notifier.SweepUnnotified(context.Background(), g.env.Clock.Now().Add(time.Hour)); err != nil || n != 0 {
		t.Fatalf("second sweep = %d, %v", n, err)
	}
	if sends.Load() != 1 {
		t.Fatalf("mails after the second sweep = %d, want 1", sends.Load())
	}
}

// wholeNight writes the whole-drive occurrence (one pass, FY "") of target scheduled at at.
func (g *pipeRig) wholeNight(targetName string, at time.Time) []store.Run {
	g.t.Helper()
	ctx := context.Background()
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: targetName, ScheduledFor: at, Trigger: "scheduled",
			Passes: []runner.PassSpec{{FY: "", Order: 0}}, EnqueuedAt: at})
		return err
	}); err != nil {
		g.t.Fatal(err)
	}
	var rows []store.Run
	for _, id := range res.RowIDs {
		rows = append(rows, g.row(id))
	}
	return rows
}

// #37: whole-drive mode, the same file locked three nights in a row: the real runner records the skipped path
// under FY "", and the real notifier raises one AAM-LCK-01 for the destination (FY "") whose mail names the
// source folder.
func TestN1Wiring_WholeDriveLockedFileRaisesLCK01(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true, mode: "whole_drive", probe: unreadable})
	night := func(at time.Time) store.Run {
		g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{lnCopied("a.txt"), lnLocked("Acc/Ledger.xlsx"), lnStats(1, 1, 0)}})
		g.tool.on("rerun", pStep{log: []map[string]any{lnStats(0, 0, 0)}})
		rows := g.wholeNight("cloud", at)
		if len(rows) != 1 || rows[0].FY != "" {
			g.t.Fatalf("whole-drive occurrence = %+v", rows)
		}
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "SKIPPED_FILES", "", "")
		return rows[0]
	}
	var last store.Run
	for i := 0; i < 3; i++ {
		if i > 0 {
			if inc := openIncidents(t, g, "cloud"); len(inc) != 0 {
				t.Fatalf("after %d nights: %+v", i, inc)
			}
			g.env.Clock.Advance(24 * time.Hour)
		}
		last = night(bdT0.Add(time.Duration(i) * 24 * time.Hour))
	}
	sk, _ := g.env.DB.SkippedPaths(context.Background(), "cloud", "")
	if len(sk) != 1 || sk[0].Streak != 3 {
		t.Fatalf("skipped record = %+v", sk)
	}
	wantKey := notify.IncidentKey("locked", "cloud", "", faults.CodeLCK01, "")
	inc := openIncidents(t, g, "cloud")
	if len(inc) != 1 || inc[0].Key != wantKey || inc[0].LastRunID == nil || *inc[0].LastRunID != last.ID {
		t.Fatalf("incidents after three nights = %+v, want one %s", inc, wantKey)
	}
	f, _ := faults.Lookup(faults.CodeLCK01)
	var found bool
	for _, m := range *g.mails {
		if strings.Contains(m.Subject, f.Title) {
			found = true
			if !strings.Contains(m.Text, "the source folder") || !strings.Contains(m.Text, "Ledger.xlsx") {
				t.Fatalf("mail text lacks the source folder or the path: %q", m.Text)
			}
		}
	}
	if !found {
		t.Fatalf("no AAM-LCK-01 mail among %d", len(*g.mails))
	}
}

// #56, incident part, through the real runReportRow: a weekly report whose mail failed (AAM-MAIL-02 from the
// report runner) ends FAILED and the real notifier opens one dashboard incident (class "mail", no alert mail); the
// next weekly report that is sent closes it. With the R1 retry (#56) the incident comes from the last of the tries.
func TestN1Wiring_ReportMailFailureIncident(t *testing.T) {
	env := tempenv.New(t, tempenv.Options{})
	cfg := auDispConfig(env)
	cfg.Notifications.Alerts = []string{"alerts@example.test"}
	var sends atomic.Int32
	ntf := notify.New(notify.Deps{
		DB:      env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: func() (secrets.Secrets, error) { return secrets.Secrets{SMTPPassword: "pw"}, nil },
		Send: func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
			sends.Add(1)
			return mail.Result{Outcome: mail.SENT, Attempts: 1}
		},
		EventLog: nopEventLog{},
		Paths:    env.Paths,
		Now:      env.Clock.Now,
	})
	d := auDispDeps(env, &cfg, nil, ntf)
	outcome := [2]string{string(status.Failed), faults.CodeMAIL02}
	d.Report = func(context.Context, report.Kind, time.Time) (string, string, string) {
		return outcome[0], outcome[1], ""
	}
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	fg, err := r.RunForeground(context.Background(), runner.ManualRequest{Job: "weekly_report", Actor: "cli:test"})
	if err != nil || len(fg.RowIDs) != 1 {
		t.Fatalf("RunForeground = %+v, %v", fg, err)
	}
	// R1 #56: the first try is followed by retries; only the last failed try (no follow-up) raises the incident.
	if inc, _ := env.DB.OpenIncidents(context.Background(), nil); len(inc) != 0 {
		t.Fatalf("incident while retries follow: %+v", inc)
	}
	tries := r1DriveRetries(t, r, env, fg.RowIDs[0], report.MailRetryMax)
	if len(tries) != report.MailRetryMax {
		t.Fatalf("tries = %d, want %d", len(tries), report.MailRetryMax)
	}
	row := tries[len(tries)-1]
	if row.Status != string(status.Failed) || row.FaultCode == nil || *row.FaultCode != faults.CodeMAIL02 {
		t.Fatalf("row = %s %v", row.Status, row.FaultCode)
	}
	inc, err := env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(inc) != 1 || inc[0].Class != "mail" || inc[0].FaultCode != faults.CodeMAIL02 || inc[0].Job != "weekly_report" ||
		inc[0].LastRunID == nil || *inc[0].LastRunID != row.ID {
		t.Fatalf("incidents = %+v, want one mail incident of the report row", inc)
	}
	if sends.Load() != 0 {
		t.Fatalf("alert mails = %d, want 0 (dashboard incident)", sends.Load())
	}
	env.Clock.Advance(time.Hour)
	outcome = [2]string{string(status.Success), ""}
	if _, err := r.RunForeground(context.Background(), runner.ManualRequest{Job: "weekly_report", Actor: "cli:test"}); err != nil {
		t.Fatal(err)
	}
	if inc, _ := env.DB.OpenIncidents(context.Background(), nil); len(inc) != 0 {
		t.Fatalf("incidents after a sent report = %+v", inc)
	}
}
