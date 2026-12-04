package rclone

import (
	"strings"
	"testing"
)

func TestBuildRepairAndChecks(t *testing.T) {
	rd := `C:\rd`
	a, err := BuildRepair(KindSMB, `C:\snap\FY26-27`, `\\nas\b\FY26-27`, rd, `C:\rd\repair.txt`, `\\nas\b\_versions\x`)
	if err != nil {
		t.Fatal(err)
	}
	if a[0] != "copy" {
		t.Fatalf("repair is %q, want copy", a[0])
	}
	j := strings.Join(a, " ")
	for _, want := range []string{`--files-from-raw C:\rd\repair.txt`, "--ignore-times", `--backup-dir \\nas\b\_versions\x --partial-suffix .aampartial`, "repair.rclone.jsonl", "--retries 1"} {
		if !strings.Contains(j, want) {
			t.Errorf("repair argv lacks %q: %s", want, j)
		}
	}
	for _, bad := range []string{"--delete", "--ignore-errors", "--exclude"} {
		if strings.Contains(j, bad) {
			t.Errorf("repair argv has %q", bad)
		}
	}
	if _, err := BuildRepair(KindSMB, "s", "r", rd, "l", ""); err == nil {
		t.Error("smb repair without backup dir accepted")
	}
	if _, err := BuildRepair(KindGCS, "s", "r", rd, "l", "x"); err == nil {
		t.Error("gcs repair with backup dir accepted")
	}
	c, err := BuildCheckList(KindGCS, "s", "r", rd, `C:\rd\copied.txt`, "recheck", `C:\rd\recheck.txt`)
	if err != nil || !strings.Contains(strings.Join(c, " "), "recheck.rclone.jsonl") || strings.Contains(strings.Join(c, " "), "--exclude") {
		t.Fatalf("recheck argv %v %v", c, err)
	}
	// A1: each listed file is looked up by itself, never through a (possibly stale) folder listing.
	for _, k := range []Kind{KindSMB, KindGCS} {
		q, err := BuildCheckList(k, "s", "r", rd, `C:\rd\copied.txt`, "check", `C:\rd\diff.txt`)
		if err != nil || !strings.Contains(strings.Join(q, " "), "--files-from-raw C:\\rd\\copied.txt --no-traverse") {
			t.Fatalf("%s quick check argv lacks --no-traverse: %v %v", k, q, err)
		}
	}
	f, err := BuildFullCheck(KindSMB, "s", "r", rd, `C:\rd\full.txt`, TreeOpts{})
	if err != nil || !strings.Contains(strings.Join(f, " "), "full_check.rclone.jsonl") || strings.Contains(strings.Join(f, " "), "--one-way") {
		t.Fatalf("full check argv %v %v", f, err)
	}
	tr, err := BuildTransfer(TransferArgs{Kind: KindSMB, Src: "s", Remote: "r", RunDir: rd, MaxDuration: 60e9, BackupDir: "b", LogStep: "rerun", ExcludeFrom: `C:\rd\exclude.txt`})
	if err != nil || !strings.Contains(strings.Join(tr, " "), `C:\rd\rerun.rclone.jsonl`) || !strings.Contains(strings.Join(tr, " "), `--exclude-from C:\rd\exclude.txt`) {
		t.Fatalf("rerun argv %v %v", tr, err)
	}
	if !validRequestSteps["rerun"] || !validRequestSteps["repair"] || !validRequestSteps["full_check"] || !validRequestSteps["recheck"] {
		t.Fatal("new steps not allowed by Tool.Run")
	}
}
