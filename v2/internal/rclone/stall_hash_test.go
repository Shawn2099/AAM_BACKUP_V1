package rclone_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"aam/internal/rclone"
	"aam/internal/testsupport"
)

// hashingStatsLine is a stats line as rclone v1.76.0 writes it while it hashes one large file for
// --track-renames (captured with the pinned rclone at --stats 100ms, 2026-12-04, review R1-2): no counter
// moves and neither `checking` nor `transferring` holds an entry until the file is done.
const hashingStatsLine = `{"time":"2026-12-04T08:57:09.5288084+05:30","level":"notice","msg":"\nTransferred:   \t          0 B / 0 B, -, 0 B/s, ETA -\nChecks:                 1 / 1, 100%, Listed 4\nElapsed time:         2.9s\n\n","stats":{"bytes":0,"checks":1,"deletedDirs":0,"deletes":0,"elapsedTime":2.9987003,"errors":0,"eta":null,"fatalError":false,"listed":4,"renames":0,"retryError":false,"serverSideCopies":0,"serverSideCopyBytes":0,"serverSideMoveBytes":0,"serverSideMoves":0,"speed":0,"totalBytes":0,"totalChecks":1,"totalTransfers":0,"transferTime":2.5044192,"transfers":0,"updatedDirs":0},"source":"accounting/stats.go:554"}`

// copyHashStatsLine is a stats line while rclone compares a 1 GiB file it has just copied (local or SMB
// destination): the transfer is at 100% and every counter is flat until the hash is done.
const copyHashStatsLine = `{"time":"2026-12-04T08:56:43.1394921+05:30","level":"notice","msg":"stats","stats":{"bytes":1073741824,"checks":0,"deletedDirs":0,"deletes":0,"elapsedTime":24.9949526,"errors":0,"eta":0,"fatalError":false,"listed":2,"renames":0,"retryError":false,"serverSideCopies":0,"speed":46847792.07357018,"totalBytes":1073741824,"totalChecks":0,"totalTransfers":1,"transferTime":24.9,"transferring":[{"bytes":1073741824,"eta":0,"group":"global_stats","name":"a/big.bin","percentage":100,"size":1073741824}],"transfers":0,"updatedDirs":0},"source":"accounting/stats.go:554"}`

func statsLines(t *testing.T, raw string, n int) []map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	out := make([]map[string]any, n)
	for i := range out {
		out[i] = m
	}
	return out
}

// R1-2: one stats line a minute, so 60 identical lines are an hour of rclone hashing one large file (about 70 GB
// at the trial box's 50 s/GB). The stall watch must not kill it; the step's own limits bound it.
func TestStallWatchDoesNotKillLongHash(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
	}{{"rename_hash", hashingStatsLine}, {"copy_hash", copyHashStatsLine}} {
		t.Run(tc.name, func(t *testing.T) {
			exe := testsupport.BuildFakerclone(t)
			script := testsupport.Script{Rules: []testsupport.Rule{{Cmd: "sync", Log: statsLines(t, tc.raw, 60), Hang: true}}}.Write(t, t.TempDir())
			t.Setenv("AAM_FAKERCLONE_SCRIPT", script)
			tool := rclone.NewTool(exe, time.Now, 20*time.Millisecond, nil)
			runDir := t.TempDir()
			res, err := tool.Run(context.Background(), rclone.Request{Step: "transfer", RunDir: runDir,
				Args: []string{"sync", "src", "dst", "--log-file", rclone.LogPath(runDir, "transfer")}, Limit: 2 * time.Second, StallWatch: true})
			if err != nil {
				t.Fatal(err)
			}
			if res.Killed != "wall" {
				t.Fatalf("Killed = %q, want wall (60 flat stats lines of a hash are not a stall)", res.Killed)
			}
		})
	}
}

// The detector still fires on a real hang: StallLines identical lines.
func TestStallDetectorStillFires(t *testing.T) {
	l := rclone.ParseLine([]byte(hashingStatsLine))
	if l.Stats == nil {
		t.Fatal("captured line has no stats")
	}
	d := rclone.NewStallDetector(rclone.StallLines)
	fired := 0
	for i := 0; i <= rclone.StallLines; i++ {
		if d.Observe(*l.Stats) {
			fired = i
			break
		}
	}
	if fired != rclone.StallLines {
		t.Fatalf("fired at line %d, want %d", fired, rclone.StallLines)
	}
	if rclone.StallLines < 180 {
		t.Fatalf("StallLines = %d: a 36 GB file hashes for more than 30 minutes (R1-2)", rclone.StallLines)
	}
}
