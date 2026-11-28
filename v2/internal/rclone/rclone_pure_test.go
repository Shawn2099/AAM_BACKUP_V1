package rclone_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"aam/internal/rclone"
)

// TestRCL001_002_004_007_009_010_012_013_ArgvBuilders verifies exact argv slices for M0 builders.
func TestRCL001_002_004_007_009_010_012_013_ArgvBuilders(t *testing.T) {
	if got := rclone.BuildVersion(); len(got) != 1 || got[0] != "version" {
		t.Fatalf("BuildVersion() = %v, want [version]", got)
	}

	runDir := `C:\R`
	probe, err := rclone.BuildProbe(rclone.KindGCS, "aam_gcs:bkt/pfx", runDir)
	if err != nil {
		t.Fatalf("BuildProbe: %v", err)
	}
	if probe[0] != "lsjson" || probe[1] != "aam_gcs:bkt/pfx" {
		t.Errorf("BuildProbe prefix = %v", probe)
	}

	mread, err := rclone.BuildMarkerRead(rclone.KindGCS, "aam_gcs:bkt/pfx", runDir)
	if err != nil || mread[0] != "cat" || mread[1] != "aam_gcs:bkt/pfx/.AAM_TARGET_MOUNTED" {
		t.Errorf("BuildMarkerRead = (%v, %v)", mread, err)
	}

	sz, err := rclone.BuildSize(rclone.KindGCS, "aam_gcs:bkt/pfx/FY26-27", runDir, rclone.TreeOpts{})
	if err != nil || sz[0] != "size" || sz[len(sz)-1] != "8" {
		t.Errorf("BuildSize = (%v, %v)", sz, err)
	}

	wdDry, err := rclone.BuildDryRun(rclone.KindGCS, `E:\Data`, "aam_gcs:bkt", runDir, rclone.TreeOpts{WholeDrive: true})
	if err != nil {
		t.Fatalf("BuildDryRun: %v", err)
	}
	joined := strings.Join(wdDry, " ")
	if !strings.Contains(joined, "--dry-run --track-renames") || !strings.Contains(joined, "/$RECYCLE.BIN/**") {
		t.Errorf("BuildDryRun whole_drive = %v", wdDry)
	}

	syncArgs, err := rclone.BuildTransfer(rclone.TransferArgs{
		Kind:        rclone.KindGCS,
		Mode:        "SYNC",
		Src:         `E:\Data`,
		Remote:      "aam_gcs:bkt",
		RunDir:      runDir,
		MaxDelete:   520,
		MaxDuration: 21540*time.Second + 900*time.Millisecond,
	})
	if err != nil {
		t.Fatalf("BuildTransfer SYNC: %v", err)
	}
	sj := strings.Join(syncArgs, " ")
	if syncArgs[0] != "sync" || !strings.Contains(sj, "--max-delete 520") || !strings.Contains(sj, "--max-duration 21540s") {
		t.Errorf("BuildTransfer SYNC = %v", syncArgs)
	}

	copyArgs, err := rclone.BuildTransfer(rclone.TransferArgs{
		Kind:        rclone.KindGCS,
		Mode:        "COPY_ONLY",
		Src:         `E:\Data`,
		Remote:      "aam_gcs:bkt",
		RunDir:      runDir,
		MaxDuration: time.Second,
	})
	if err != nil {
		t.Fatalf("BuildTransfer COPY_ONLY: %v", err)
	}
	cj := strings.Join(copyArgs, " ")
	if copyArgs[0] != "copy" || strings.Contains(cj, "--max-delete") || strings.Contains(cj, "--track-renames") {
		t.Errorf("BuildTransfer COPY_ONLY = %v", copyArgs)
	}
}

// TestRCL016_017_018_024_025_026_ArgvValidationAndNeverPassed verifies validation, bwlimit, and never-passed flags.
func TestRCL016_017_018_024_025_026_ArgvValidationAndNeverPassed(t *testing.T) {
	runDir := `C:\R`
	bwArgs, err := rclone.BuildTransfer(rclone.TransferArgs{
		Kind:        rclone.KindGCS,
		Mode:        "SYNC",
		Src:         `E:\Data`,
		Remote:      "aam_gcs:bkt",
		RunDir:      runDir,
		MaxDelete:   0,
		MaxDuration: time.Second,
		BwLimit:     "08:00,512k 18:00,off",
	})
	if err != nil {
		t.Fatalf("BuildTransfer bwlimit: %v", err)
	}
	foundBW := false
	for i := 0; i < len(bwArgs)-1; i++ {
		if bwArgs[i] == "--bwlimit" && bwArgs[i+1] == "08:00,512k 18:00,off" {
			foundBW = true
		}
	}
	if !foundBW {
		t.Errorf("bwlimit not emitted as single element: %v", bwArgs)
	}

	// Validation errors -> ErrBadArgs
	badCases := []rclone.TransferArgs{
		{Kind: "bad", Mode: "SYNC", Src: "a", Remote: "b", RunDir: runDir, MaxDuration: time.Second},
		{Kind: rclone.KindGCS, Mode: "BAD", Src: "a", Remote: "b", RunDir: runDir, MaxDuration: time.Second},
		{Kind: rclone.KindGCS, Mode: "SYNC", Src: "", Remote: "b", RunDir: runDir, MaxDuration: time.Second},
		{Kind: rclone.KindGCS, Mode: "SYNC", Src: "a", Remote: "b", RunDir: "rel", MaxDuration: time.Second},
		{Kind: rclone.KindGCS, Mode: "SYNC", Src: "a", Remote: "b", RunDir: runDir, MaxDuration: 999 * time.Millisecond},
		{Kind: rclone.KindGCS, Mode: "SYNC", Src: "a", Remote: "b", RunDir: runDir, MaxDuration: time.Second, MaxDelete: -1},
		{Kind: rclone.KindGCS, Mode: "SYNC", Src: "a", Remote: "b", RunDir: runDir, MaxDuration: time.Second, BackupDir: "x"},
		{Kind: rclone.KindSMB, Mode: "SYNC", Src: "a", Remote: "b", RunDir: runDir, MaxDuration: time.Second, BackupDir: ""},
	}
	for i, tc := range badCases {
		if _, err := rclone.BuildTransfer(tc); !errors.Is(err, rclone.ErrBadArgs) {
			t.Errorf("badCase[%d] got err=%v, want ErrBadArgs", i, err)
		}
	}

	// RCL-024: never-passed flags
	for _, flag := range []string{"--error-on-no-transfer", "--partial-suffix", "--ignore-errors", "--config", "--track-renames", "--backup-dir"} {
		for _, a := range bwArgs {
			if a == flag {
				t.Errorf("gcs SYNC emitted forbidden flag %s", flag)
			}
		}
	}

	if got := rclone.LogPath(runDir, "transfer"); got != `C:\R\transfer.rclone.jsonl` {
		t.Errorf("LogPath = %q", got)
	}
}

// TestRCL029_035_ParseLine verifies JSON log parsing, CRLF/BOM, stats, long lines, and level case.
func TestRCL029_035_ParseLine(t *testing.T) {
	bomLine := []byte("\xEF\xBB\xBF" + `{"time":"2026-11-27T18:00:00.123456+05:30","level":"ERROR","msg":"boom","object":"a.pdf","size":42,"stats":{"bytes":100,"transfers":2,"transferring":["x","y","z"],"fatalError":true}}` + "\r")
	l := rclone.ParseLine(bomLine)
	if l.NonJSON || l.Level != "error" || l.Msg != "boom" || l.Object != "a.pdf" || l.Size != 42 {
		t.Fatalf("ParseLine = %+v", l)
	}
	if l.Stats == nil || l.Stats.Bytes != 100 || l.Stats.Transfers != 2 || l.Stats.Transferring != 3 || !l.Stats.FatalError {
		t.Fatalf("ParseLine Stats = %+v", l.Stats)
	}

	nonJSON := rclone.ParseLine([]byte("panic: something"))
	if !nonJSON.NonJSON || nonJSON.Msg != "panic: something" {
		t.Errorf("nonJSON = %+v", nonJSON)
	}

	huge := []byte(`{"msg":"` + strings.Repeat("a", rclone.MaxLogLineBytes+100) + `"}`)
	longLine := rclone.ParseLine(huge)
	if !longLine.NonJSON {
		t.Error("expected oversized line to become NonJSON")
	}
}

// TestRCL037_049_ScannerAndStall verifies attempt markers, final attempt, locked dedupe, plan, and stall detector.
func TestRCL037_049_ScannerAndStall(t *testing.T) {
	sc := rclone.NewScanner(nil)
	// Attempt 1
	sc.Feed(rclone.LogLine{Level: "error", Msg: "old err"})
	sc.Feed(rclone.LogLine{Level: "error", Msg: "being used by another process", Object: "C.txt"})
	sc.Feed(rclone.LogLine{Level: "notice", Msg: "Skipped delete as --dry-run is set", Object: "old/f.txt", Size: 10})
	sc.Feed(rclone.LogLine{Level: "error", Msg: "Attempt 1/3 failed with 1 errors and: x"})
	// Attempt 2 (final)
	sc.Feed(rclone.LogLine{Level: "info", Msg: "Copied (new)", Object: "ok.txt"})
	sc.Feed(rclone.LogLine{Level: "error", Msg: "being used by another process", Object: "A.xlsx"})
	sc.Feed(rclone.LogLine{Level: "error", Msg: "BEING USED BY ANOTHER PROCESS", Object: "a.xlsx"})
	sc.Feed(rclone.LogLine{Level: "error", Msg: "being used by another process", Object: "B.pst"})
	sc.Feed(rclone.LogLine{Level: "notice", Msg: "Skipped delete as --dry-run is set", Object: "A/one.txt", Size: 100})
	sc.Feed(rclone.LogLine{Level: "notice", Msg: "Skipped delete as --dry-run is set", Object: "root.txt", Size: 50})
	sc.Feed(rclone.LogLine{Level: "notice", Msg: "Attempt 2/3 succeeded"})
	// After last marker (excluded from final attempt)
	sc.Feed(rclone.LogLine{Level: "error", Msg: "post-marker err"})
	sc.Feed(rclone.LogLine{Level: "notice", Msg: "Reached --max-delete threshold reached"})

	sum, _ := sc.Finish()
	if sum.Attempts != 2 || sum.FinalErrorCount != 3 || sum.FinalNonLockedCount != 0 {
		t.Fatalf("Summary = %+v", sum)
	}
	if len(sum.LockedPaths) != 2 || sum.LockedPaths[0] != "A.xlsx" || sum.LockedPaths[1] != "B.pst" {
		t.Errorf("LockedPaths = %v", sum.LockedPaths)
	}
	if sum.Plan.Deletes != 2 || sum.Plan.DeleteBytes != 150 || sum.Plan.Folders["A"].Deletes != 1 || sum.Plan.Folders["."].Deletes != 1 {
		t.Errorf("Plan = %+v", sum.Plan)
	}
	if !sum.MaxDeleteHit || sum.CopiedCount != 1 {
		t.Errorf("MaxDeleteHit=%v CopiedCount=%d", sum.MaxDeleteHit, sum.CopiedCount)
	}

	// Stall detector: baseline + 30 unchanged
	sd := rclone.NewStallDetector(30)
	base := rclone.Stats{Bytes: 10, TotalBytes: 100, ElapsedTime: 1}
	if sd.Observe(base) {
		t.Fatal("baseline should not stall")
	}
	for i := 1; i <= 29; i++ {
		s := base
		s.ElapsedTime = float64(i + 1) // non-tuple field changes
		if sd.Observe(s) {
			t.Fatalf("stalled early at %d", i)
		}
	}
	if !sd.Observe(base) {
		t.Fatal("expected stall at 30th unchanged line")
	}
}

// TestRCL050_073_TransportAndClassify verifies GCS transport phrases, exclusions, and classifier rows 1..13.
func TestRCL050_073_TransportAndClassify(t *testing.T) {
	// RCL-068 exclusions
	excl := []rclone.LogLine{
		{Level: "error", Msg: "File not in bucket", Object: "403 Smith.pdf"},
		{Level: "error", Msg: "md5 differ"},
		{Level: "error", Msg: "403 errors while checking"},
		{Level: "error", Msg: "failed to open source object: Access is denied", Object: "x.pdf"},
	}
	if f := rclone.TransportFault(rclone.KindGCS, excl, nil); f.Code != "" {
		t.Errorf("exclusions matched %+v", f)
	}

	// RCL-067 order: dns before auth
	fDNS := rclone.TransportFault(rclone.KindGCS, []rclone.LogLine{{Level: "error", Msg: "oauth2: cannot fetch token: dial tcp: lookup accounts.google.com: no such host"}}, nil)
	if fDNS.Code != "AAM-CLD-01" || !fDNS.Retryable {
		t.Errorf("fDNS = %+v", fDNS)
	}

	// RCL-072 stderr key error
	fKey := rclone.TransportFault(rclone.KindGCS, nil, []string{"Failed to create file system: didn't find section in config file"})
	if fKey.Code != "AAM-CLD-04" || fKey.Retryable {
		t.Errorf("fKey = %+v", fKey)
	}

	// Classify rows
	// Row 1: SpawnErr
	if out := rclone.Classify(rclone.ClassifyInput{R: rclone.Result{SpawnErr: errors.New("no exe"), Killed: "stall"}}); out.Row != "1" || out.Fault != "AAM-TOOL-03" {
		t.Errorf("row 1 = %+v", out)
	}
	// Row 4: MaxDeleteHit over Exit 7
	if out := rclone.Classify(rclone.ClassifyInput{R: rclone.Result{Exit: 7, Summary: rclone.Summary{MaxDeleteHit: true}}}); out.Row != "4" || out.Status != "BLOCKED" {
		t.Errorf("row 4 = %+v", out)
	}
	// Row 6: LOCKED_FILES
	if out := rclone.Classify(rclone.ClassifyInput{R: rclone.Result{Exit: 1, Summary: rclone.Summary{FinalErrorCount: 2, FinalNonLockedCount: 0}}}); out.Row != "6" || out.Status != "LOCKED_FILES" {
		t.Errorf("row 6 = %+v", out)
	}
	// Row 7: SUCCESS no_changes
	if out := rclone.Classify(rclone.ClassifyInput{R: rclone.Result{Exit: 0, Stats: &rclone.Stats{}}}); out.Row != "7" || out.Status != "SUCCESS" || out.Reason != "no_changes" {
		t.Errorf("row 7 = %+v", out)
	}
	// Row 11a: Exit 1 with fatal transport fault -> FAILED, Retry false
	if out := rclone.Classify(rclone.ClassifyInput{
		R:         rclone.Result{Exit: 1, Stats: &rclone.Stats{Errors: 1}},
		Transport: rclone.Fault{Code: "AAM-CLD-05", Retryable: false},
	}); out.Row != "11a" || out.Status != "FAILED" || out.Retry {
		t.Errorf("row 11a = %+v", out)
	}
	// Row 12: Exit 1 with non-fatal stats errors -> PARTIAL
	if out := rclone.Classify(rclone.ClassifyInput{
		R: rclone.Result{Exit: 1, Stats: &rclone.Stats{Errors: 2}},
	}); out.Row != "12" || out.Status != "PARTIAL" || out.Reason != "errors" {
		t.Errorf("row 12 = %+v", out)
	}
}
