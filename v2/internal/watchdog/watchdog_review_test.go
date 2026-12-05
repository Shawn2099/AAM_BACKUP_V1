package watchdog_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/sched"
	"aam/internal/core/status"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/watchdog"
	"aam/internal/winsys"
)

// Tests of the watchdog pass for the findings of docs/reviews/2026-12-03_phaseA_watchdog_review.md.

// Finding D with the real notifier (no fake): the stored password cannot be read under SYSTEM, so notify
// stores the alert but cannot mail it; the watchdog then sends it directly.
func TestRunSecretsFailureFallsBackToDirectMail(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	st := r.state()
	st.LastStart, st.StoppedSince, st.LastRun = base.Add(-time.Hour), base.Add(-20*time.Minute), base.Add(-10*time.Minute)
	if err := watchdog.SaveState(r.env.Paths.WatchdogState(), st); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "automatic"}
	cfg := r.cfg
	cfg.Notifications.Alerts = []string{"office@firm.test"}
	sent := 0
	err := watchdog.Run(context.Background(), watchdog.Deps{
		Paths:      r.env.Paths,
		Now:        func() time.Time { return r.now },
		Win:        r.win,
		LoadConfig: func(string) (*config.Config, error) { return &cfg, nil },
		OpenDB:     r.db,
		Secrets:    func() (secrets.Secrets, error) { return secrets.Secrets{}, errors.New("dpapi: key not valid for use") },
		MailSend: func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
			sent++
			return mail.Result{Outcome: mail.SENT}
		},
		Fallback: r.fb,
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.win.starts != 0 {
		t.Fatal("started within 24 h of the last start")
	}
	if sent != 0 {
		t.Fatalf("notify mailed %d times without a password", sent)
	}
	if !slices.Equal(r.fb.sent, []string{faults.CodeSVC01}) {
		t.Fatalf("direct mails = %v, want [SVC01]", r.fb.sent)
	}
	inc, _ := r.env.DB.GetIncident(context.Background(), notify.IncidentKey("service", "", "", faults.CodeSVC01, ""))
	if inc == nil || inc.ClosedAt != nil {
		t.Fatalf("SVC01 incident not stored for a later retry: %+v", inc)
	}
}

// Finding D: a kill mail that cannot go out (notify and direct both fail) is kept and sent on a later pass.
// Finding I: a second freeze within 24 h of the kill is alerted, not killed.
func TestRunKillMailRetriedAndOneKillPerDay(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	if err := sched.WriteHeartbeat(r.env.Paths, base.Add(-45*time.Minute), 999, "b1"); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 999}
	r.ntf.oneOffErr = fmt.Errorf("%w: FAILED_TEMP", notify.ErrNotSent)
	r.fb.err = errors.New("smtp unreachable")

	r.run()
	r.now = base.Add(10 * time.Minute)
	r.run()
	if len(r.win.killed) != 1 {
		t.Fatalf("killed = %v, want one kill", r.win.killed)
	}
	if st := r.state(); st.PendingMail[string(watchdog.AlertKilledFrozen)].IsZero() {
		t.Fatalf("undelivered kill mail not kept: %+v", st.PendingMail)
	}

	// Mail works again: the kept mail goes out once.
	r.ntf.oneOffErr, r.fb.err = nil, nil
	r.now = base.Add(20 * time.Minute)
	r.run()
	if n := len(r.ntf.oneOffs); n != 2 || r.ntf.oneOffs[1] != faults.CodeSVC04 {
		t.Fatalf("one-off attempts = %v, want a retry of SVC04", r.ntf.oneOffs)
	}
	if st := r.state(); len(st.PendingMail) != 0 {
		t.Fatalf("delivered kill mail still pending: %+v", st.PendingMail)
	}

	// The restarted service (same fake PID, heartbeat still not written) freezes again: no second kill.
	r.now = base.Add(30 * time.Minute)
	r.run()
	r.now = base.Add(40 * time.Minute)
	r.run()
	if len(r.win.killed) != 1 {
		t.Fatalf("killed again within 24 h: %v", r.win.killed)
	}
	if !slices.Contains(r.ntf.codes(), faults.CodeSVC03) {
		t.Fatalf("raised = %v, want SVC03 for the second freeze", r.ntf.codes())
	}
	if len(r.ntf.oneOffs) != 2 {
		t.Fatalf("kill mail sent again: %v", r.ntf.oneOffs)
	}
}

// Finding J: between the exe swap and the service's migration the database is not migrated yet: no SYS11 mail.
func TestRunNotMigratedDatabaseNoAlert(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.db = func(context.Context) (*store.DB, error) { return nil, fmt.Errorf("open: %w", store.ErrNotMigrated) }
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "disabled"}
	r.run()
	if len(r.fb.sent) != 0 {
		t.Fatalf("direct mails = %v, want none for a not-yet-migrated database", r.fb.sent)
	}
	// A damaged database is still alerted.
	r.db = func(context.Context) (*store.DB, error) { return nil, store.ErrCorruptNoBackup }
	r.now = base.Add(10 * time.Minute)
	r.run()
	if !slices.Equal(r.fb.sent, []string{faults.CodeSYS11}) {
		t.Fatalf("direct mails = %v, want [SYS11]", r.fb.sent)
	}
}

// Finding F: a maintenance flag that exists but cannot be read counts as present: no start.
func TestRunUnreadableMaintenanceFlagCountsAsPresent(t *testing.T) {
	r := newRig(t)
	r.markMorningDone()
	r.markStoppedFor(20 * time.Minute)
	// A folder where the flag file should be: it exists (fresh file time) but cannot be read as a file.
	if err := os.MkdirAll(r.env.Paths.MaintenanceFlag(), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(r.env.Paths.MaintenanceFlag(), base.Add(-time.Minute), base.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := sched.ReadMaintenanceFlag(r.env.Paths, base); err == nil {
		t.Skip("this platform reads a folder as an empty file; the rule is covered by TestFindingF_MaintenanceActive")
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "automatic"}
	r.run()
	if r.win.starts != 0 {
		t.Fatal("started while an unreadable maintenance flag exists")
	}
}

// Finding E: LoadState tells a read error (content unknown, do not overwrite) from a parse error (reset).
func TestLoadStateReadVersusParseError(t *testing.T) {
	r := newRig(t)
	path := r.env.Paths.WatchdogState()
	if err := os.MkdirAll(path, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := watchdog.LoadState(path); !errors.Is(err, watchdog.ErrStateUnreadable) || errors.Is(err, watchdog.ErrStateCorrupt) {
		t.Fatalf("read error = %v, want ErrStateUnreadable only", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := watchdog.LoadState(path); !errors.Is(err, watchdog.ErrStateCorrupt) {
		t.Fatalf("parse error = %v, want ErrStateCorrupt", err)
	}
	// A pass with an unreadable state (a folder in its place) writes nothing over it.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(path, 0o750); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateStopped, StartType: "automatic"}
	r.run()
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		t.Fatalf("unreadable state replaced: %v %v", fi, err)
	}
}

// Finding B through the database: the cloud occurrence due at 03:00 is QUEUED behind the NAS run at 07:00;
// the service is alive: no missed alert.
func TestRunMorningCheckQueuedBehindAnotherJob(t *testing.T) {
	r := newRig(t)
	r.cfg.Cloud.Schedule = "daily 03:00"
	r.cfg.NAS = &config.NAS{Schedule: "daily 02:00"}
	r.now = time.Date(2026, 12, 3, 7, 0, 0, 0, buildinfo.IST())
	nasDue := time.Date(2026, 12, 3, 2, 0, 0, 0, buildinfo.IST())
	cloudDue := time.Date(2026, 12, 3, 3, 0, 0, 0, buildinfo.IST())
	insertRun(t, r.env.DB, "nas", nasDue, nasDue, string(status.Running))
	ctx := context.Background()
	// The tick queues the cloud row at its due time (enqueued_at 03:00, in time for the night, P225); r.env.DB's
	// clock (10:00) would date it after the 06:00 stop, a service that started late.
	r.now = cloudDue
	db, err := r.db(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "scheduled", ScheduledFor: cloudDue, Status: string(status.Queued)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	r.now = time.Date(2026, 12, 3, 7, 0, 0, 0, buildinfo.IST())
	if err := sched.WriteHeartbeat(r.env.Paths, r.now.Add(-time.Minute), 999, "b1"); err != nil {
		t.Fatal(err)
	}
	r.win.info = winsys.ServiceInfo{State: winsys.StateRunning, StartType: "automatic", Pid: 999}
	r.run()
	if len(r.ntf.raised) != 0 {
		t.Fatalf("missed alert for a queued backup: %+v", r.ntf.raised)
	}
	if r.state().LastMorningCheck != "2026-12-03" {
		t.Fatal("morning check not recorded")
	}
}

// Finding G (P94): the direct fallback mail also goes to the support list kept in last_good_alerts.json.
func TestFallbackMailGoesToSupport(t *testing.T) {
	r := newRig(t)
	sink := smtpsink.Start(t, smtpsink.Options{STARTTLS: true})
	host, port := sink.Addr()
	lg := notify.LastGood{
		FirmName: "Firm", SMTPHost: host, SMTPPort: port, SMTPUsername: "a@firm.test", Sender: "a@firm.test",
		Alerts: []string{"office@firm.test"}, Reports: []string{}, Support: []string{"help@vendor.test"},
		SMTPPasswordDPAPI: base64.StdEncoding.EncodeToString([]byte("pw")),
	}
	b, _ := json.Marshal(lg)
	if err := os.WriteFile(r.env.Paths.LastGoodAlerts(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	fb := watchdog.DefaultFallback{
		Path:      r.env.Paths.LastGoodAlerts(),
		Timeout:   10 * time.Second,
		Unprotect: func(b []byte) ([]byte, error) { return b, nil },
		RootCAs:   sink.CA(),
	}
	if err := fb.Send(context.Background(), faults.CodeSYS11, base); err != nil {
		t.Fatalf("fallback send: %v", err)
	}
	if !sink.Wait(5*time.Second, 1) {
		t.Fatal("no mail received")
	}
	got := sink.Mails()[0].To
	if !slices.Contains(got, "office@firm.test") || !slices.Contains(got, "help@vendor.test") {
		t.Fatalf("fallback mail to = %v", got)
	}
	if !strings.Contains(sink.Mails()[0].Subject, "CRITICAL") {
		t.Fatalf("subject = %q", sink.Mails()[0].Subject)
	}
}
