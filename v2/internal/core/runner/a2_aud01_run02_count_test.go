package runner_test

// S4 (pilot review): the same real-caller shape as a1_chk01_count_test.go for the other two mails that name a
// count: AAM-RUN-02 (runs.errors) and AAM-AUD-01 (the audit's differences). The runner writes the row, the real
// notify.Notifier builds the mail, and the sent mail is read. notify/runvars_test.go feeds hand-made rows only.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/audit"
	"aam/internal/core/faults"
	"aam/internal/core/target"
	"aam/internal/core/verify"
	"aam/internal/notify"
	"aam/internal/rclone"
	"aam/internal/runlog"
	"aam/internal/store"
	"aam/internal/testsupport"
	"aam/internal/testsupport/tempenv"
)

func mailWithText(t *testing.T, g *pipeRig, subjectPart string) string {
	t.Helper()
	subjects := []string{}
	for _, m := range *g.mails {
		if strings.Contains(m.Subject, subjectPart) {
			return m.Text
		}
		subjects = append(subjects, m.Subject)
	}
	t.Fatalf("no mail with %q in the subject among %d sent: %q", subjectPart, len(*g.mails), subjects)
	return ""
}

// Two files rclone could not copy (not locked, so no rerun): the pass ends PARTIAL and runs.errors is 2.
// AAM-RUN-02 is dashboard-only (C1, never mailed), so what the real notifier produces is the incident the
// dashboard shows: its stored text must name 2 files.
func TestS4_RunErrorsCountReachesIncident(t *testing.T) {
	g := newPipeRig(t, pipeOpts{realNotify: true, probe: func(string, string, bool) (bool, string) { return false, "locked" }})
	g.tool.on("transfer", pStep{exit: 1, log: []map[string]any{
		{"level": "error", "msg": "something new", "object": "a.txt"},
		{"level": "error", "msg": "something else", "object": "b.txt"},
		lnStats(0, 2, 0)}})
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "PARTIAL", "errors", faults.CodeRUN02)
	if len(*g.mails) != 0 {
		t.Fatalf("RUN-02 is dashboard-only, %d mails sent", len(*g.mails))
	}
	inc, err := g.env.DB.GetIncident(context.Background(), notify.IncidentKey("run_failed", "cloud", "FY26-27", faults.CodeRUN02, ""))
	if err != nil || inc == nil {
		t.Fatalf("no RUN-02 incident: %v %v", inc, err)
	}
	vars := map[string]string{}
	if err := json.Unmarshal([]byte(inc.DetailJSON), &vars); err != nil {
		t.Fatalf("incident detail: %v", err)
	}
	what := faults.Render(faults.CodeRUN02, vars).What
	if strings.Contains(what, "unknown number") || !strings.Contains(what, "AAM Backup could not copy 2 files") {
		t.Fatalf("incident text does not name 2 files: %q (vars %v)", what, vars)
	}
}

// audSource is the audit's source view with nothing found: a "+" entry has no source time, so it is not
// "pending" and the audit fails closed (VER-106 shape).
type audSource struct{}

func (audSource) SourceTimes(string, []string) map[string]verify.TimeInfo   { return nil }
func (audSource) AncestorTimes(string, []string) map[string]verify.TimeInfo { return nil }
func (audSource) DestTimes(string, []string) map[string]verify.TimeInfo     { return nil }
func (audSource) NewestTime(context.Context, string, []string) (verify.TimeInfo, error) {
	return verify.TimeInfo{}, nil
}

// audNotifier is the audit driver's own notifier (Raise/AuditEnd); the mail under test comes from the row.
type audNotifier struct{}

func (audNotifier) Raise(context.Context, notify.Event) error           { return nil }
func (audNotifier) AuditEnd(context.Context, string, bool, int64) error { return nil }

// A weekly audit that finds two differences through the real audit driver and the real runner ends
// AUDIT_FAILED; the AAM-AUD-01 mail names 2 files.
func TestS4_AuditDifferencesCountReachesMail(t *testing.T) {
	exe := testsupport.BuildFakerclone(t)
	base := t.TempDir()
	t.Setenv("AAM_FAKERCLONE_CALLS", filepath.Join(base, "calls.jsonl"))
	cloud := &pipeTarget{name: "cloud", kind: "gcs", root: "aam_gcs:bucket"}
	g := newPipeRig(t, pipeOpts{realNotify: true, targets: []target.Target{cloud},
		audit: func(env *tempenv.Env, cfg *config.Config, targets map[string]target.Target) *audit.Job {
			return audit.New(audit.Deps{
				Store:   env.DB,
				Tool:    *rclone.NewTool(exe, env.Clock.Now, 0, nil),
				Targets: targets,
				Notify:  audNotifier{},
				Source:  audSource{},
				Config:  func() *config.Config { return cfg },
				Now:     env.Clock.Now,
				Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
				OddNames: func(context.Context, string, bool) ([]rclone.SkipCandidate, error) {
					return nil, nil
				},
			})
		}})
	ctx := context.Background()
	now := g.env.Clock.Now()
	// A good transferred backup of another year: the audit has a baseline (as audit_test.go seeds it).
	err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{Job: "backup", Target: "cloud", FY: "FY24-25", Trigger: "schedule",
			ScheduledFor: now, Status: "QUEUED", AppVersion: "test", DetailJSON: "{}"})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: now, BootID: "boot-test", PID: 1}); err != nil {
			return err
		}
		if err := tx.StartTransfer(ctx, id, now); err != nil {
			return err
		}
		if err := tx.SetMode(ctx, id, "SYNC", nil); err != nil {
			return err
		}
		return tx.Finish(ctx, id, store.Terminal{Status: "SUCCESS", EndedAt: now, DetailPatch: `{"deletes_held": false}`})
	})
	if err != nil {
		t.Fatal(err)
	}
	dl := now.Add(6 * time.Hour)
	var ids []int64
	err = g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		ids, err = tx.InsertOccurrence(ctx, []store.NewRun{{Job: "weekly_audit", Target: "cloud", FY: "FY26-27", PassOrder: 1,
			Trigger: "scheduled", ScheduledFor: now, DeadlineAt: &dl, Status: "QUEUED", AppVersion: "test", DetailJSON: "{}"}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// fakerclone writes the check's diff.txt into the run folder the runner will create for this row.
	day, leaf := runlog.Name(now, "weekly_audit", "cloud", "FY26-27", ids[0])
	diff := filepath.Join(g.env.Paths.RunLogsDir(), day, leaf, "diff.txt")
	script := testsupport.Script{Rules: []testsupport.Rule{{Cmd: "check", Exit: 1,
		WriteFiles: []testsupport.FileSpec{{Path: diff, Body: "+ new.txt\n+ other.txt\n"}}}}}.Write(t, base)
	t.Setenv("AAM_FAKERCLONE_SCRIPT", script)
	if err := os.MkdirAll(filepath.Join(g.src, "FY26-27"), 0o750); err != nil {
		t.Fatal(err)
	}
	row, err := g.env.DB.GetRun(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	g.run(ctx, row)
	g.wantStatus(ids[0], "AUDIT_FAILED", "*", faults.CodeAUD01)
	body := mailWithText(t, g, "The weekly check found differences")
	if strings.Contains(body, "unknown number") || !strings.Contains(body, "2 files") {
		t.Fatalf("mail does not name 2 files:\n%s", body)
	}
}
