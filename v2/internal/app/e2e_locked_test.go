package app

// E2E-144 (04 FLOWS s12, row "Locked escalation (a) and (b)"): the composed app's notifier raises one
// AAM-LCK-01 ACTION for a locked path and closes it with file_copied when a later good row no longer lists it.
//
// Rigs: the composed app from c20cCompose (real SQLite in tempenv, loopback SMTP sink with AUTH and STARTTLS,
// fake clock). The backup rows are seeded with detail_json {"locked_count":1,"locked_paths":[P]} because the
// runner does not write those keys yet (D-237 is being added by another agent). The ending row is handed to
// the composed notifier's OnRunEnd directly, as the runner does at run end. Rows are seeded one night at a
// time, oldest first, so each OnRunEnd sees only the rows that exist at that point.

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/core/faults"
	"aam/internal/notify"
	"aam/internal/store"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
)

const (
	e2eDLockedPath = `Accounts\Ledger 2026.xlsx`
	e2eDLockedFY   = "FY26-27"
	e2eDAlertMail  = "ops@example.test"
)

// e2eDLockedDetail is the detail_json of a backup row that lists the given locked paths (07 s6.8.3).
func e2eDLockedDetail(count int, paths ...string) string {
	if paths == nil {
		paths = []string{}
	}
	b, _ := json.Marshal(map[string]any{"locked_count": count, "locked_paths": paths})
	return string(b)
}

// e2eDNight inserts one terminal backup row for (cloud, FY26-27) started at the given night, and returns it.
func e2eDNight(t *testing.T, env *tempenv.Env, at time.Time, detail string) store.Run {
	t.Helper()
	ctx := context.Background()
	env.Clock.Set(at)
	var id int64
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: "cloud", FY: e2eDLockedFY, PassOrder: 1, Trigger: "scheduled",
			ScheduledFor: at, Status: "QUEUED", AppVersion: "test", DetailJSON: detail,
		})
		if err != nil {
			return err
		}
		return tx.MarkRunning(ctx, id, store.RunStart{StartedAt: at, BootID: "boot-e2e144", PID: 4144, RunDir: `C:\run`})
	}); err != nil {
		t.Fatalf("insert backup row at %s: %v", at, err)
	}
	term := store.Terminal{Status: "SUCCESS", EndedAt: at, DetailPatch: "{}"}
	if err := env.DB.Write(ctx, func(tx *store.Tx) error { return tx.Finish(ctx, id, term) }); err != nil {
		t.Fatalf("finish backup row %d: %v", id, err)
	}
	run, err := env.DB.GetRun(ctx, id)
	if err != nil {
		t.Fatalf("GetRun(%d): %v", id, err)
	}
	return run
}

// e2eDEnd hands a terminal row to the composed notifier's OnRunEnd, as the runner does at run end.
func e2eDEnd(t *testing.T, a *App, run store.Run) {
	t.Helper()
	if err := a.Notify.OnRunEnd(context.Background(), run, notify.RunEndInfo{}); err != nil {
		t.Fatalf("OnRunEnd(run %d): %v", run.ID, err)
	}
}

// e2eDMailCount counts the captured mails with the subject prefix whose body names the locked path.
func e2eDMailCount(sink *smtpsink.Sink, prefix string) int {
	n := 0
	for _, m := range sink.Mails() {
		if strings.HasPrefix(m.Subject, prefix) && strings.Contains(m.Body, e2eDLockedPath) {
			n++
		}
	}
	return n
}

// e2eDIncidentKey is the incident key of the locked path on cloud FY26-27 (14 s6.8 step 4).
func e2eDIncidentKey() string {
	sum := sha1.Sum([]byte(strings.ToLower(e2eDLockedPath)))
	return notify.IncidentKey("locked", "cloud", e2eDLockedFY, faults.CodeLCK01, hex.EncodeToString(sum[:])[:12])
}

// e2eDCompose composes the app with the loopback sink, and alerts set so ACTION mails have a recipient.
func e2eDCompose(t *testing.T, env *tempenv.Env, sink *smtpsink.Sink) *App {
	t.Helper()
	cfg := c20cConfig(env, sink)
	cfg.Notifications.Alerts = []string{e2eDAlertMail}
	var hits atomic.Int64
	a, err := c20cCompose(env.Paths, cfg, env.Secrets, env.DB, env.Clock.Now, c20cEventLog{}, m4Clock(t, env, 0, &hits),
		c20cSeams{mailSend: c20cMailSend(sink)})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	return a
}

// TestE2E_144a_SevenNightsLockedOneActionThenFileCopied: the path is locked in each of 7 nights, which raises
// exactly one AAM-LCK-01 ACTION. The next night a good row no longer lists it, which closes the incident with
// note file_copied and sends one RESOLVED mail.
func TestE2E_144a_SevenNightsLockedOneActionThenFileCopied(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	a := e2eDCompose(t, env, sink)
	base := env.Clock.Now()
	night := func(i int) time.Time { return base.Add(-time.Duration(i) * 24 * time.Hour) }

	// Nights 6..0 (oldest first), each listing the path. The 7th night (i=0) is the one that escalates.
	for i := 6; i >= 0; i-- {
		run := e2eDNight(t, env, night(i), e2eDLockedDetail(1, e2eDLockedPath))
		e2eDEnd(t, a, run)
		if i > 0 {
			if n := e2eDMailCount(sink, "[AAM ACTION] "); n != 0 {
				t.Fatalf("after %d locked nights ACTION mails = %d, want 0 before the 7th", 7-i, n)
			}
		}
	}
	if n := len(sink.Mails()); n != 1 {
		t.Fatalf("after 7 locked nights total mails = %d, want exactly 1 ACTION", n)
	}
	if n := e2eDMailCount(sink, "[AAM ACTION] "); n != 1 {
		t.Fatalf("ACTION mails naming the path = %d, want 1", n)
	}

	// Night 8: a good row that does not list the path closes the incident as file_copied.
	copied := e2eDNight(t, env, night(-1), e2eDLockedDetail(0))
	e2eDEnd(t, a, copied)

	inc, err := env.DB.GetIncident(context.Background(), e2eDIncidentKey())
	if err != nil {
		t.Fatalf("GetIncident: %v", err)
	}
	if inc == nil {
		t.Fatalf("no locked incident for the path")
	}
	if inc.ClosedAt == nil {
		t.Fatalf("incident still open after a good row without the path")
	}
	if inc.CloseNote == nil || *inc.CloseNote != "file_copied" {
		t.Errorf("close note = %v, want file_copied", inc.CloseNote)
	}
	if n := e2eDMailCount(sink, "[AAM RESOLVED] "); n != 1 {
		t.Errorf("RESOLVED mails naming the path = %d, want 1", n)
	}
	if n := e2eDMailCount(sink, "[AAM ACTION] "); n != 1 {
		t.Errorf("ACTION mails after close = %d, want still 1", n)
	}
}

// TestE2E_144b_BaselineTwoRowsLockedOneAction: with baseline_since:cloud set, the path locked in both of the
// first two rows since the baseline raises one ACTION (rule b, days 2). The older row before the baseline
// does not list the path.
func TestE2E_144b_BaselineTwoRowsLockedOneAction(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	a := e2eDCompose(t, env, sink)
	base := env.Clock.Now()
	night := func(i int) time.Time { return base.Add(-time.Duration(i) * 24 * time.Hour) }

	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyBaselineSince("cloud"), night(0).Add(-36*time.Hour))
	}); err != nil {
		t.Fatalf("SetTime(baseline_since:cloud): %v", err)
	}

	e2eDEnd(t, a, e2eDNight(t, env, night(2), e2eDLockedDetail(0)))
	e2eDEnd(t, a, e2eDNight(t, env, night(1), e2eDLockedDetail(1, e2eDLockedPath)))
	if n := len(sink.Mails()); n != 0 {
		t.Fatalf("after one locked row since baseline total mails = %d, want 0", n)
	}
	e2eDEnd(t, a, e2eDNight(t, env, night(0), e2eDLockedDetail(1, e2eDLockedPath)))

	if n := len(sink.Mails()); n != 1 {
		t.Fatalf("total mails after two locked rows since baseline = %d, want exactly 1", n)
	}
	if n := e2eDMailCount(sink, "[AAM ACTION] "); n != 1 {
		t.Fatalf("ACTION mails naming the path = %d, want 1", n)
	}
	inc, err := env.DB.GetIncident(ctx, e2eDIncidentKey())
	if err != nil || inc == nil {
		t.Fatalf("locked incident missing: %v", err)
	}
	var vars map[string]string
	if err := json.Unmarshal([]byte(inc.DetailJSON), &vars); err != nil {
		t.Fatalf("incident detail_json: %v", err)
	}
	if vars["days"] != "2" {
		t.Errorf("incident days = %q, want 2 (rule b)", vars["days"])
	}
}
