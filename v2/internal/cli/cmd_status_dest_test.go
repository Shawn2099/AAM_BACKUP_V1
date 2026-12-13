package cli_test

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/cli"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// P212: `aam status` prints, per destination, enabled or manual, the last run (scheduled, status, end), the
// next due time and the number of open incidents. It only reads.
func TestStatusPrintsDestinations(t *testing.T) {
	cfg := `schema_version = 1
firm_name = "Test Firm"
[source]
mode = "fy"
path = ` + strconv.Quote(t.TempDir()) + `
[cloud]
bucket = "test-bucket"
schedule = "daily 22:00"
[nas]
path = '\\nashost\share'
username = "aam"
schedule = "manual"
max_hours = 8
[notifications]
smtp_host = "smtp.gmail.com"
smtp_port = 587
smtp_username = "a@example.test"
sender = "a@example.test"
alerts = ["ops@example.test"]
`
	te := tempenv.New(t, tempenv.Options{ConfigTOML: cfg})
	ist := buildinfo.IST()
	sched := time.Date(2026, 12, 3, 22, 0, 0, 0, ist)
	end := time.Date(2026, 12, 3, 23, 15, 0, 0, ist)
	ctx := context.Background()
	if err := te.DB.Write(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY26-27", Trigger: "scheduled",
			ScheduledFor: sched, Status: "SUCCESS", EndedAt: &end})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"a", "b"} {
		if err := te.DB.PutIncident(ctx, store.Incident{Key: key, Class: "run_failed", Kind: "ACTION", FaultCode: "AAM-CLD-01",
			Target: "cloud", Job: "backup", OpenedAt: sched}); err != nil {
			t.Fatal(err)
		}
	}
	var out, errb bytes.Buffer
	now := func() time.Time { return time.Date(2026, 12, 4, 9, 0, 0, 0, ist) }
	code := cli.Run(cli.Env{Stdout: &out, Stderr: &errb, Paths: te.Paths, Now: now, Win: fakeWin{elevated: true}}, []string{"status"})
	if code != cli.ExitOK {
		t.Fatalf("exit %d: %s %s", code, out.String(), errb.String())
	}
	got := out.String()
	for _, want := range []string{
		"Am I protected? No. You must do something. Read the rows below.",
		"cloud | FY26-27 (This Year): ",
		"cloud: enabled (daily 22:00)",
		"last run: SUCCESS (scheduled), scheduled 2026-12-03 22:00 IST, ended 2026-12-03 23:15 IST",
		"next backup: 2026-12-04 22:00 IST",
		"open problems: 2",
		"nas: manual",
		"last run: none yet",
		"next backup: none (manual: use Run Backup Now)",
		"open problems: 0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("status output lacks %q:\n%s", want, got)
		}
	}
}
