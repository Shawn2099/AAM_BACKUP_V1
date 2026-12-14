package runlog_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/runlog"
)

// TestLOG101_102_103_Name verifies run folder naming in IST for fy, whole_drive, and non-target jobs.
func TestLOG101_102_103_Name(t *testing.T) {
	ist := buildinfo.IST()
	day, leaf := runlog.Name(time.Date(2026, time.November, 27, 18, 5, 0, 0, ist), "backup", "cloud", "FY26-27", 42)
	if day != "2026-11-27" || leaf != "1805_backup_cloud_FY26-27_42" {
		t.Errorf("LOG-101 got (%q, %q)", day, leaf)
	}

	_, leafWD := runlog.Name(time.Date(2026, time.November, 27, 18, 5, 0, 0, ist), "backup", "nas", "", 42)
	if leafWD != "1805_backup_nas_42" {
		t.Errorf("LOG-102 whole_drive got %q", leafWD)
	}

	_, leafMaint := runlog.Name(time.Date(2026, time.November, 27, 6, 0, 0, 0, ist), "maintenance", "", "", 7)
	if leafMaint != "0600_maintenance_7" {
		t.Errorf("LOG-102 maint got %q", leafMaint)
	}

	utc := time.Date(2026, time.November, 27, 20, 0, 0, 0, time.UTC)
	dayUTC, leafUTC := runlog.Name(utc, "backup", "cloud", "", 1)
	if dayUTC != "2026-11-28" || !strings.HasPrefix(leafUTC, "0130_") {
		t.Errorf("LOG-103 got (%q, %q), want day 2026-11-28 leaf 0130_...", dayUTC, leafUTC)
	}
}

// TestLOG104_CreateInvalidInputs verifies Create rejects invalid job, target, fy, and id.
func TestLOG104_CreateInvalidInputs(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	cases := []struct {
		job, target, fy string
		id              int64
	}{
		{"x", "cloud", "", 1},
		{"backup", "c", "", 1},
		{"backup", "cloud", "FY26", 1},
		{"backup", "cloud", "", 0},
		{"backup", "cloud", "..", 1},
	}
	for _, tc := range cases {
		if _, err := runlog.Create(root, now, tc.job, tc.target, tc.fy, tc.id); err == nil {
			t.Errorf("Create(%+v) succeeded, want error", tc)
		}
	}
}

// TestLOG105_CreateIdempotent verifies Create twice returns the same path without error.
func TestLOG105_CreateIdempotent(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, time.November, 27, 18, 5, 0, 0, buildinfo.IST())
	d1, err := runlog.Create(root, now, "backup", "cloud", "", 10)
	if err != nil {
		t.Fatalf("first Create: %v", err)
	}
	d2, err := runlog.Create(root, now, "backup", "cloud", "", 10)
	if err != nil || d1.Path != d2.Path {
		t.Fatalf("second Create = (%v, %v), want %s", d2, err, d1.Path)
	}
}

// TestLOG106_107_AppendCommandAndRedaction verifies commands.jsonl format, env name stripping, and secret redaction.
func TestLOG106_107_AppendCommandAndRedaction(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, time.November, 27, 18, 5, 0, 0, buildinfo.IST())
	d, err := runlog.Create(root, now, "backup", "cloud", "", 11)
	if err != nil {
		t.Fatal(err)
	}

	err = runlog.AppendCommand(d, runlog.Command{
		Time:       now,
		Step:       "transfer",
		Argv:       []string{"rclone", "sync", "abcdefgh12", "x=abcdefgh12", "abc"},
		Env:        []string{"RCLONE_CONFIG_AAM_GCS_SERVICE_ACCOUNT_FILE=secretpath", "PLAIN_VAR"},
		Exit:       0,
		LimitS:     3600,
		DurationMS: 1200,
	}, []string{"abcdefgh12", "ab"})
	if err != nil {
		t.Fatalf("AppendCommand: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(d.Path, "commands.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Time   string   `json:"time"`
		Step   string   `json:"step"`
		Argv   []string `json:"argv"`
		Env    []string `json:"env"`
		Exit   int      `json:"exit"`
		LimitS int64    `json:"limit_s"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal commands.jsonl: %v", err)
	}
	if got.Argv[2] != "<redacted>" || got.Argv[3] != "<redacted>" || got.Argv[4] != "abc" {
		t.Errorf("argv redaction = %v", got.Argv)
	}
	if got.Env[0] != "RCLONE_CONFIG_AAM_GCS_SERVICE_ACCOUNT_FILE" || got.Env[1] != "PLAIN_VAR" {
		t.Errorf("env = %v", got.Env)
	}
}

// TestLOG112_DirFileValidation verifies unknown file names and step names return an error.
func TestLOG112_DirFileValidation(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, time.November, 27, 18, 5, 0, 0, buildinfo.IST())
	d, err := runlog.Create(root, now, "backup", "cloud", "", 12)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.File("x.txt"); err == nil {
		t.Error("File(\"x.txt\") succeeded, want error")
	}
	if _, err := d.StepLog("foo"); err == nil {
		t.Error("StepLog(\"foo\") succeeded, want error")
	}
	if p, err := d.StepLog("transfer"); err != nil || !strings.HasSuffix(p, "transfer.rclone.jsonl") {
		t.Errorf("StepLog(\"transfer\") = (%q, %v)", p, err)
	}
}
