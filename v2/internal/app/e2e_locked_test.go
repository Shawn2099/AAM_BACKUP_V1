package app

// E2E-144, brought to ARCHITECTURE s6 and s13 ("a file skipped 3 nights is critical", one mail per run, A6):
// the composed app's notifier raises one critical AAM-LCK-01 for (target, year) when a path's skipped_paths
// streak reaches 3, and closes it with file_copied when a later good row no longer skips it. The 7-row rule and
// the baseline rule (b) are gone.
//
// Rigs: the composed app from c20cCompose (real SQLite in tempenv, loopback SMTP sink with AUTH and STARTTLS,
// fake clock). Each night writes the row's detail (skipped, locked_count, locked_paths) and its skipped_paths
// record as the runner's pipeline does, then hands the row to the composed notifier's OnRunEnd. Rows are seeded
// one night at a time, oldest first.

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/buildinfo"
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

// e2eDNight inserts one terminal backup row for (cloud, FY26-27) started at the given night that skipped the
// given paths, records them in skipped_paths as the runner's recordSkipped does, and returns the row.
func e2eDNight(t *testing.T, env *tempenv.Env, at time.Time, paths ...string) store.Run {
	t.Helper()
	ctx := context.Background()
	env.Clock.Set(at)
	if paths == nil {
		paths = []string{}
	}
	d := map[string]any{"locked_count": len(paths), "locked_paths": paths, "without_snapshot": false}
	var sp []map[string]string
	for _, p := range paths {
		sp = append(sp, map[string]string{"path": p, "kind": "file"})
	}
	if len(sp) > 0 {
		d["skipped"] = sp
	}
	b, _ := json.Marshal(d)
	detail := string(b)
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
	st := "SUCCESS"
	if len(paths) > 0 {
		st = "SKIPPED_FILES"
		night := at.In(buildinfo.IST())
		rec := store.SkippedRecord{Target: "cloud", FY: e2eDLockedFY, Night: night.Format("2006-01-02"),
			PrevNight: night.AddDate(0, 0, -1).Format("2006-01-02"), RunID: id}
		for _, p := range paths {
			rec.Paths = append(rec.Paths, store.SkippedPathIn{Path: p, Kind: "file", Msg: "locked"})
		}
		if err := env.DB.RecordSkippedPaths(ctx, rec); err != nil {
			t.Fatalf("record skipped paths: %v", err)
		}
	}
	term := store.Terminal{Status: st, EndedAt: at, DetailPatch: "{}"}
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

// e2eDIncidentKey is the skipped-files incident key of cloud FY26-27: one per destination and year (A6).
func e2eDIncidentKey() string {
	return notify.IncidentKey("locked", "cloud", e2eDLockedFY, faults.CodeLCK01, "")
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

// TestE2E_144a_ThreeNightsSkippedOneCriticalThenFileCopied: the path is skipped on 3 nights in a row, which
// raises exactly one critical AAM-LCK-01. The next night a good row no longer skips it, which closes the incident
// with note file_copied and sends one RESOLVED mail.
func TestE2E_144a_ThreeNightsSkippedOneCriticalThenFileCopied(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	a := e2eDCompose(t, env, sink)
	base := env.Clock.Now()
	night := func(i int) time.Time { return base.Add(-time.Duration(i) * 24 * time.Hour) }

	// Nights 2..0 (oldest first), each skipping the path. The 3rd night (i=0) is the one that escalates.
	for i := 2; i >= 0; i-- {
		e2eDEnd(t, a, e2eDNight(t, env, night(i), e2eDLockedPath))
		if i > 0 {
			if n := len(sink.Mails()); n != 0 {
				t.Fatalf("after %d skipped nights mails = %d, want 0 before the 3rd", 3-i, n)
			}
		}
	}
	if n := len(sink.Mails()); n != 1 {
		t.Fatalf("after 3 skipped nights total mails = %d, want exactly 1", n)
	}
	if n := e2eDMailCount(sink, "[AAM Backup CRITICAL] "); n != 1 {
		t.Fatalf("CRITICAL mails naming the path = %d, want 1", n)
	}

	// Night 4: a good row that does not skip the path closes the incident as file_copied.
	e2eDEnd(t, a, e2eDNight(t, env, night(-1)))

	inc, err := env.DB.GetIncident(context.Background(), e2eDIncidentKey())
	if err != nil {
		t.Fatalf("GetIncident: %v", err)
	}
	if inc == nil {
		t.Fatalf("no skipped-files incident")
	}
	if inc.ClosedAt == nil {
		t.Fatalf("incident still open after a good row without the path")
	}
	if inc.CloseNote == nil || *inc.CloseNote != "file_copied" {
		t.Errorf("close note = %v, want file_copied", inc.CloseNote)
	}
	if n := e2eDMailCount(sink, "[AAM Backup RESOLVED] "); n != 1 {
		t.Errorf("RESOLVED mails naming the path = %d, want 1", n)
	}
	if n := e2eDMailCount(sink, "[AAM Backup CRITICAL] "); n != 1 {
		t.Errorf("CRITICAL mails after close = %d, want still 1", n)
	}
}

// TestE2E_144b_BaselineRuleGone: the old rule (b) escalated after two rows since baseline_since. Under the
// 3-night rule two skipped nights since the baseline mail nothing; the third does, with days 3.
func TestE2E_144b_BaselineRuleGone(t *testing.T) {
	env := c20cEnv(t)
	sink := c20cSink(t)
	a := e2eDCompose(t, env, sink)
	base := env.Clock.Now()
	night := func(i int) time.Time { return base.Add(-time.Duration(i) * 24 * time.Hour) }

	ctx := context.Background()
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyBaselineSince("cloud"), night(1).Add(-12*time.Hour))
	}); err != nil {
		t.Fatalf("SetTime(baseline_since:cloud): %v", err)
	}
	e2eDEnd(t, a, e2eDNight(t, env, night(3)))
	e2eDEnd(t, a, e2eDNight(t, env, night(2), e2eDLockedPath))
	e2eDEnd(t, a, e2eDNight(t, env, night(1), e2eDLockedPath))
	if n := len(sink.Mails()); n != 0 {
		t.Fatalf("after two skipped nights since the baseline mails = %d, want 0", n)
	}
	e2eDEnd(t, a, e2eDNight(t, env, night(0), e2eDLockedPath))
	if n := e2eDMailCount(sink, "[AAM Backup CRITICAL] "); n != 1 || len(sink.Mails()) != 1 {
		t.Fatalf("mails after the third night = %d (naming the path %d), want exactly 1", len(sink.Mails()), n)
	}
	inc, err := env.DB.GetIncident(ctx, e2eDIncidentKey())
	if err != nil || inc == nil {
		t.Fatalf("skipped-files incident missing: %v", err)
	}
	var vars map[string]string
	if err := json.Unmarshal([]byte(inc.DetailJSON), &vars); err != nil {
		t.Fatalf("incident detail_json: %v", err)
	}
	if vars["days"] != "3" || vars["count"] != "1" {
		t.Errorf("incident vars = %+v, want days 3, count 1", vars)
	}
}
