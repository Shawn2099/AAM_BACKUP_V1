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

// P306 (2.1.2): an open large-deletion notice (AAM-DEL-01) on both destinations, while every backup after it
// is SUCCESS, is "needs your attention", not "you must do something". The final tests of 2026-12-14 read
// "Am I protected? No. You must do something." here.
func TestStatusDeletionNoticeIsAttentionNotNo(t *testing.T) {
	cfg := `schema_version = 1
firm_name = "Test Firm"
[source]
mode = "fy"
path = ` + strconv.Quote(t.TempDir()) + `
[cloud]
bucket = "test-bucket"
schedule = "daily 21:45"
[nas]
path = '\\nashost\share'
username = "aam"
schedule = "daily 21:46"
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
	ctx := context.Background()
	opened := time.Date(2026, 12, 14, 13, 36, 0, 0, ist)
	for _, tg := range []string{"cloud", "nas"} {
		if err := te.DB.Write(ctx, func(tx *store.Tx) error {
			if err := tx.SetTime(ctx, store.KeyBaselineSince(tg), opened.Add(-30*24*time.Hour)); err != nil {
				return err
			}
			if err := tx.SetTime(ctx, store.KeyInstalledAt, opened.Add(-30*24*time.Hour)); err != nil {
				return err
			}
			// The deletion run, then a later Run Backup Now: both SUCCESS.
			for _, start := range []time.Time{opened.Add(-time.Minute), opened.Add(30 * time.Minute)} {
				end := start.Add(5 * time.Minute)
				id, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: tg, FY: "FY26-27", Trigger: "manual",
					ScheduledFor: start, Status: "QUEUED"})
				if err != nil {
					return err
				}
				if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: start, BootID: "boot-test", PID: 1}); err != nil {
					return err
				}
				if err := tx.Finish(ctx, id, store.Terminal{Status: "SUCCESS", EndedAt: end, DetailPatch: "{}"}); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := te.DB.PutIncident(ctx, store.Incident{Key: "deletion:" + tg + ":FY26-27:AAM-DEL-01:2026-12-14",
			Class: "deletion", Kind: "ACTION", Critical: true, FaultCode: "AAM-DEL-01", Target: tg, FY: "FY26-27",
			Job: "backup", OpenedAt: opened}); err != nil {
			t.Fatal(err)
		}
	}
	var out, errb bytes.Buffer
	now := func() time.Time { return time.Date(2026, 12, 14, 14, 30, 0, 0, ist) }
	code := cli.Run(cli.Env{Stdout: &out, Stderr: &errb, Paths: te.Paths, Now: now, Win: fakeWin{elevated: true}}, []string{"status"})
	if code != cli.ExitOK {
		t.Fatalf("exit %d: %s %s", code, out.String(), errb.String())
	}
	got := out.String()
	if !strings.Contains(got, "Am I protected? Yes, but something needs your attention. Read the rows below.") {
		t.Errorf("status answer is not \"needs your attention\":\n%s", got)
	}
	if strings.Contains(got, "You must do something") || strings.Contains(got, "(red)") {
		t.Errorf("a deletion notice with good backups must not read as not protected:\n%s", got)
	}
	for _, want := range []string{
		"cloud | FY26-27 (This Year): Open problem: Many files were deleted from the backup (amber)",
		"nas | FY26-27 (This Year): Open problem: Many files were deleted from the backup (amber)",
		"open problems: 1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("status output lacks %q:\n%s", want, got)
		}
	}
}
