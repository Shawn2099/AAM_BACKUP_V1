package support

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/store"
)

// F1, F21, F7, F27: the bundle carries the trace, mail attempts, settings history, audit, skipped paths, heartbeat,
// Event Log text and crash output, and still removes every secret value from all of them.
func TestSUPLOG_BundleHasHistorySourcesAndScrubsSecrets(t *testing.T) {
	f := newFixture(t, true)
	p := f.env.Paths
	ctx := context.Background()

	mustWrite(t, filepath.Join(p.TraceDir(), f.dayName(0)+".jsonl"), []byte(`{"step":"S6","note":"`+testSMTPPass+`"}`+"\n"))
	mustWrite(t, filepath.Join(p.TraceDir(), f.dayName(9)+".jsonl"), []byte("{\"step\":\"old\"}\n"))
	mustWrite(t, p.Heartbeat(), []byte(`{"at":"2026-11-28T17:59:00+05:30","pid":1}`+"\n"))
	mustWrite(t, p.WatchdogState(), []byte(`{"seen":true}`+"\n"))
	mustWrite(t, filepath.Join(p.LogsDir(), "crash-"+f.dayName(0)+"-175900-4242.txt"), []byte("fatal error: concurrent map writes\n"+testNASPass+"\n"))
	mustWrite(t, filepath.Join(p.LogsDir(), "crash-"+f.dayName(0)+"-175901-4243.txt"), nil) // empty: left out

	errText := "535 auth failed for " + testSMTPPass
	if err := f.env.DB.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertNotification(ctx, store.Notification{Kind: "ACTION", Audience: "alerts", Subject: "s", Outcome: "FAILED_PERM", Error: &errText})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.env.DB.RecordConfigChange(ctx, store.ConfigChangeRecord{At: f.now, Actor: "web:test", Changes: []store.Change{
		{Key: "notifications.healthcheck_url", OldValue: "https://hc-ping.com/" + testHCToken, NewValue: "https://hc-ping.com/" + testHCToken + "-2"},
		{Key: "network.proxy", OldValue: "http://proxyuser:proxyPW-99@proxy.example.test:3128", NewValue: ""},
		{Key: "firm_name", OldValue: "A", NewValue: "B"},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := f.env.DB.AppendAudit(ctx, store.Actor{Kind: store.ActorWeb, Name: "tester", Role: "admin"}.Event("settings.save", "", nil)); err != nil {
		t.Fatal(err)
	}
	runIDs := f.seedRuns(1, []byte("{\"event\":\"run\"}\n"))
	if err := f.env.DB.RecordSkippedPaths(ctx, store.SkippedRecord{Target: "nas", FY: "FY26-27", Night: "2026-11-27", PrevNight: "2026-11-26", RunID: runIDs[0],
		Paths: []store.SkippedPathIn{{Path: `D:\Clients\locked.xlsx`, Kind: "file", Msg: "in use"}}}); err != nil {
		t.Fatal(err)
	}

	env := f.baseEnv()
	env.EventLog = func(ctx context.Context, max int) (string, error) {
		return "Event[0]\n  Description: MAIL-01: subject - 535 " + testSMTPPass + "\n", nil
	}
	path, err := Build(ctx, env, Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	b := openBundle(t, path)

	for _, name := range []string{
		"trace/" + f.dayName(0) + ".jsonl", "notifications_recent.json", "incidents_recent.json", "config_changes.json",
		"audit_recent.json", "skipped_paths.json", "run/heartbeat", "run/watchdog_state.json", "eventlog.txt",
		"logs/crash-" + f.dayName(0) + "-175900-4242.txt",
	} {
		if !b.has(name) {
			t.Errorf("entry %s missing; entries: %v", name, b.names)
		}
	}
	if b.has("trace/"+f.dayName(9)+".jsonl") || b.has("logs/crash-"+f.dayName(0)+"-175901-4243.txt") {
		t.Errorf("an old trace day or an empty crash file is in the bundle: %v", b.names)
	}
	for name, data := range b.data {
		for _, secret := range []string{testSMTPPass, testNASPass, testHCToken, "proxyPW-99", "proxyuser"} {
			if strings.Contains(string(data), secret) {
				t.Errorf("%s still holds secret value %q", name, secret)
			}
		}
	}
	if cc := string(b.data["config_changes.json"]); !strings.Contains(cc, "hc-ping.com") || !strings.Contains(cc, "proxy.example.test") {
		t.Errorf("config_changes.json lost the host of the healthcheck or proxy: %s", cc)
	}
	if !strings.Contains(string(b.data["notifications_recent.json"]), "FAILED_PERM") {
		t.Errorf("notifications_recent.json has no FAILED_PERM row")
	}

	// With NoFileNames the skipped paths and audit details stay out.
	path2, err := Build(ctx, func() Env { e := env; return e }(), Options{NoFileNames: true, OutDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Build NoFileNames: %v", err)
	}
	b2 := openBundle(t, path2)
	if b2.has("skipped_paths.json") {
		t.Errorf("skipped_paths.json is in a no-file-names bundle")
	}
}
