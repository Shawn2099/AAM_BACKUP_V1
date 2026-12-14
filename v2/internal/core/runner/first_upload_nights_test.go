package runner_test

// Pilot question: the client's first cloud upload takes several nights, each one stopped by the time budget
// (rclone exit 10). Through the real runner, the real store and the real notify.Notifier (mail sends are
// counted, never made), the nights while no good backup exists must be PARTIAL first_upload, raise no incident
// and send no mail; the night that finishes is SUCCESS, with no mail either (AAM-RUN-07 is not mailed, P201).
// The 07:00 morning check is covered in watchdog (decide_test.go "first upload continues"); the weekly check
// skip in audit and notify (TestFirstUploadAuditSendsNoMail).

import (
	"context"
	"testing"
	"time"

	"aam/internal/core/runner"
	"aam/internal/store"
)

func TestPilot_FirstUploadNightsQuietThenSuccess(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true})
	ctx := context.Background()
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		return tx.SetTime(ctx, store.KeyBaselineSince("cloud"), bdT0.Add(-24*time.Hour))
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		at := bdT0.Add(time.Duration(i) * 24 * time.Hour)
		if i > 0 {
			g.env.Clock.Advance(24 * time.Hour)
		}
		if i < 2 {
			g.tool.on("transfer", pStep{exit: 10, log: []map[string]any{lnCopied("a.txt"), lnStats(1, 0, 0)}})
		} else {
			g.tool.on("transfer", pStep{log: []map[string]any{lnCopied("a.txt"), lnStats(1, 0, 0)}})
		}
		rows := g.nightOccurrence("cloud", at)
		g.run(ctx, rows[0])
		if i < 2 {
			g.wantStatus(rows[0].ID, "PARTIAL", "first_upload", "")
			if fu, err := runner.FirstUploadState(ctx, g.env.DB, "cloud"); err != nil || !fu {
				t.Fatalf("night %d: first upload state = %v, %v; want true", i+1, fu, err)
			}
		} else {
			g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
			if fu, err := runner.FirstUploadState(ctx, g.env.DB, "cloud"); err != nil || fu {
				t.Fatalf("after the last night: first upload state = %v, %v; want false", fu, err)
			}
		}
		if inc := openIncidents(t, g, "cloud"); len(inc) != 0 {
			t.Fatalf("night %d: incidents = %+v, want none", i+1, inc)
		}
		if n := len(*g.mails); n != 0 {
			t.Fatalf("night %d: %d mails sent, want none: %+v", i+1, n, *g.mails)
		}
	}
}
