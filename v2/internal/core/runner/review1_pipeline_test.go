package runner_test

// Regression tests of production review 1 (docs/reviews/2026-12-04_prod_review_1_pipeline.md), through the real
// backup run (executeBackupRun) on the pipeline rig where the review says the unit tests hid the fault.

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/core/guard"
	"aam/internal/core/runner"
	"aam/internal/rclone"
	"aam/internal/source"
)

// R1-2: the check steps run without the stall watch (each has a wall limit); the sync keeps it.
func TestR1_2_CheckStepsWithoutStallWatch(t *testing.T) {
	g := newPipeRig(t, pipeOpts{checkNight: true, clockOK: true})
	g.tool.on("full_check", pStep{exit: 1, diff: "= doc.txt\n* b.txt\n"})
	deadline := bdT0.Add(4 * time.Hour)
	rows := g.occurrence("cloud", &deadline)
	g.run(context.Background(), rows[0])
	for _, step := range []string{"check", "full_check", "repair", "recheck"} {
		calls := g.tool.steps(step)
		if len(calls) == 0 {
			t.Fatalf("step %s did not run; detail %s", step, g.row(rows[0].ID).DetailJSON)
		}
		for _, c := range calls {
			if c.StallWatch {
				t.Errorf("step %s runs with the stall watch", step)
			}
			if c.Limit <= 0 {
				t.Errorf("step %s has no wall limit", step)
			}
		}
	}
	for _, c := range g.tool.steps("transfer") {
		if !c.StallWatch {
			t.Error("the sync lost its stall watch")
		}
	}
}

// r1Example is a concrete entry that one tree-filter rule excludes: the name, and whether it is a folder.
func r1Example(rule string) (string, bool) {
	name := strings.TrimPrefix(rule, "/")
	dir := false
	if strings.HasSuffix(name, "/**") {
		name, dir = strings.TrimSuffix(name, "/**"), true
	}
	return strings.ReplaceAll(name, "*", "0001"), dir
}

// R1-1: for every rule of the sync's tree filter, a source that holds only an entry the rule excludes is empty to
// the G1 walk, so a destination with files is BLOCKED AAM-SRC-03 (SAFE-1), never "proceed".
func TestR1_1_G1IgnoresEverySyncExclude(t *testing.T) {
	type rc struct {
		rule  string
		whole bool
	}
	var rules []rc
	for _, r := range rclone.OfficeTempExcludes {
		rules = append(rules, rc{r, false}, rc{r, true})
	}
	for _, r := range rclone.WholeDriveExcludes {
		rules = append(rules, rc{r, true})
	}
	for _, c := range rules {
		name, dir := r1Example(c.rule)
		t.Run(fmt.Sprintf("%s_whole=%v", name, c.whole), func(t *testing.T) {
			root := t.TempDir()
			p := filepath.Join(root, name)
			if dir {
				if err := os.MkdirAll(p, 0o755); err != nil {
					t.Fatal(err)
				}
				p = filepath.Join(p, "deleted.xlsx")
			}
			if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			res, err := source.FirstRegularFile(context.Background(), root, runner.G1Ignore(c.whole))
			if err != nil {
				t.Fatal(err)
			}
			if res.FirstFile != "" {
				t.Fatalf("walk found %q, which the sync excludes (%s)", res.FirstFile, c.rule)
			}
			n := int64(5000)
			d := guard.Decide(guard.Measurement{Target: &guard.TargetFacts{MarkerPresent: true, MarkerID: "a", AdoptedID: "a"}, DestFiles: &n,
				Walk: &guard.Walk{FirstFile: res.FirstFile}}, guard.Inputs{Target: "cloud", Mode: "fy", FY: "FY26-27"})
			if d.Outcome != "block" || d.Code != "AAM-SRC-03" {
				t.Fatalf("Decide = %s/%s, want block AAM-SRC-03", d.Outcome, d.Code)
			}
		})
	}
	// The walk still finds what the sync copies: a real file next to an excluded one, a name that only looks like a
	// lock file, a file in a folder named like a lock file, a root-only rule's name below the root.
	for _, rel := range []string{"ledger.xlsx", "a~$b.xlsx", `~$dir\inner.xlsx`, `sub\pagefile.sys`} {
		root := t.TempDir()
		_ = os.WriteFile(filepath.Join(root, "~$x.xlsx"), []byte("x"), 0o600)
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := source.FirstRegularFile(context.Background(), root, runner.G1Ignore(true))
		if err != nil || res.FirstFile != rel {
			t.Errorf("%s: walk = (%q, %v), want the file", rel, res.FirstFile, err)
		}
	}
}

// R1-1 through the real run: the year folder holds only an Office lock file while the backup has files: BLOCKED
// AAM-SRC-03 and no sync.
func TestR1_1_LockFileOnlyYearBlocked(t *testing.T) {
	g := newPipeRig(t, pipeOpts{})
	yd := filepath.Join(g.src, "FY26-27")
	if err := os.Remove(filepath.Join(yd, "doc.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(yd, "~$ledger.xlsx"), []byte("lock"), 0o600); err != nil {
		t.Fatal(err)
	}
	rows := g.occurrence("cloud", nil)
	g.run(context.Background(), rows[0])
	g.wantStatus(rows[0].ID, "BLOCKED", "*", "AAM-SRC-03")
	if n := len(g.tool.steps("transfer")); n != 0 {
		t.Fatalf("sync ran %d times on a source rclone sees as empty", n)
	}
}

// R1-1 and P185: the old year's final backup on a folder that holds only a lock file never retires the year.
func TestR1_1_LockFileOnlyOldYearNotRetired(t *testing.T) {
	for _, destCount := range []string{`{"count":5,"bytes":500}`, `{"count":0,"bytes":0}`} {
		t.Run(destCount, func(t *testing.T) {
			g := finRig(t, true)
			yd := filepath.Join(g.src, finPrev)
			if err := os.Remove(filepath.Join(yd, "doc.txt")); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(yd, "~$ledger.xlsx"), []byte("lock"), 0o600); err != nil {
				t.Fatal(err)
			}
			g.tool.guard.sizeStdout = destCount
			prev := finPrevOnly(g, bdT0, "scheduled")
			g.run(context.Background(), prev)
			if st := finState(g); st == "retired" {
				t.Fatalf("year retired; row %s %s", g.row(prev.ID).Status, g.row(prev.ID).DetailJSON)
			}
			if n := len(g.tool.steps("transfer")); n != 0 {
				t.Fatalf("sync ran %d times", n)
			}
		})
	}
}

// R1-5: rclone check --files-from-raw skips a listed file it cannot find at the source and exits 0 with nothing
// compared. The quick check must not pass then; a listed file gone from the source since the copy is excused.
func TestR1_5_QuickCheckNeedsEveryCopiedFileCompared(t *testing.T) {
	t.Run("nothing compared", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{})
		g.tool.on("check", pStep{exit: 0, diff: ""})
		rows := g.occurrence("cloud", nil)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "CHECK_FAILED", "could_not_check", "AAM-CHK-02")
	})
	t.Run("one of two compared", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{})
		if err := os.WriteFile(filepath.Join(g.src, "FY26-27", "b.txt"), []byte("b"), 0o600); err != nil {
			t.Fatal(err)
		}
		g.tool.on("transfer", pStep{log: []map[string]any{lnCopied("doc.txt"), lnCopied("b.txt"), lnStats(2, 0, 0)}})
		g.tool.on("check", pStep{exit: 0, diff: "= doc.txt\n"})
		rows := g.occurrence("cloud", nil)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "CHECK_FAILED", "could_not_check", "AAM-CHK-02")
	})
	t.Run("diff file unreadable", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{})
		removed := 0
		g.tool.on("check", pStep{exit: 0, hook: func() {
			_ = filepath.WalkDir(g.env.Paths.RunLogsDir(), func(p string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() && d.Name() == "diff.txt" {
					if os.Remove(p) == nil {
						removed++
					}
				}
				return nil
			})
		}})
		rows := g.occurrence("cloud", nil)
		g.run(context.Background(), rows[0])
		if removed != 1 {
			t.Fatalf("diff files removed = %d, want 1", removed)
		}
		g.wantStatus(rows[0].ID, "CHECK_FAILED", "could_not_check", "AAM-CHK-02")
	})
	t.Run("missing from the snapshot is never excused", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{})
		g.tool.on("transfer", pStep{log: []map[string]any{lnCopied("doc.txt"), lnCopied("moved.txt"), lnStats(2, 0, 0)}})
		g.tool.on("check", pStep{exit: 0, diff: "= doc.txt\n"})
		rows := g.occurrence("cloud", nil)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "CHECK_FAILED", "could_not_check", "AAM-CHK-02")
	})
	t.Run("vanished from the live drive since the copy is excused", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{noSnap: true})
		g.tool.on("transfer", pStep{log: []map[string]any{lnCopied("doc.txt"), lnCopied("moved.txt"), lnStats(2, 0, 0)}})
		g.tool.on("check", pStep{exit: 0, diff: "= doc.txt\n"})
		rows := g.occurrence("cloud", nil)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "SUCCESS", "", "")
		v := g.detail(rows[0].ID)["verify"].(map[string]any)
		if v["ExcusedVanished"] != float64(1) {
			t.Fatalf("verify = %v, want one vanished file excused", v)
		}
	})
}

// R1-9: the quick check may use the pass's remaining time, never less than its 30 minutes.
func TestR1_9_QuickCheckLimitScales(t *testing.T) {
	t.Run("single pass gets the time left", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{})
		deadline := bdT0.Add(4 * time.Hour)
		rows := g.occurrence("cloud", &deadline)
		g.run(context.Background(), rows[0])
		g.wantStatus(rows[0].ID, "SUCCESS", "*", "")
		c := g.tool.steps("check")
		if len(c) != 1 || c[0].Limit <= runner.StepLimitCheck {
			t.Fatalf("check limit = %v, want more than %v", c[0].Limit, runner.StepLimitCheck)
		}
	})
	t.Run("first of two passes, share used up: still 30 minutes", func(t *testing.T) {
		g := newPipeRig(t, pipeOpts{years: []string{"FY25-26", "FY26-27"}})
		deadline := bdT0.Add(4 * time.Hour)
		n := 0
		g.tool.on("transfer", pStep{log: []map[string]any{lnCopied("doc.txt"), lnStats(1, 0, 0)}, hook: func() {
			n++
			g.env.Clock.Advance(2*time.Hour + time.Minute)
		}})
		rows := g.occurrence("cloud", &deadline)
		g.run(context.Background(), rows[0])
		c := g.tool.steps("check")
		if len(c) == 0 || c[0].Limit != runner.StepLimitCheck {
			t.Fatalf("first check limit = %v, want %v", c, runner.StepLimitCheck)
		}
	})
}

// unreadableSetting makes reads of one settings key fail (a SQL error at SELECT time) while every other key and
// every write still works: the table is renamed and a view with INSTEAD OF triggers takes its name.
func unreadableSetting(t *testing.T, dbPath, key string) {
	t.Helper()
	raw, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, q := range []string{
		`INSERT OR IGNORE INTO settings("key", value) VALUES ('` + key + `', '0')`, // the row must exist to be read
		`ALTER TABLE settings RENAME TO settings_real`,
		`CREATE VIEW settings AS SELECT "key", CASE WHEN "key" = '` + key + `' THEN json('{broken') ELSE value END AS value FROM settings_real`,
		`CREATE TRIGGER settings_ins INSTEAD OF INSERT ON settings BEGIN INSERT OR REPLACE INTO settings_real("key", value) VALUES (NEW."key", NEW.value); END`,
		`CREATE TRIGGER settings_del INSTEAD OF DELETE ON settings BEGIN DELETE FROM settings_real WHERE "key" = OLD."key"; END`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// R1-8: the destination holds another install's marker and this install's adopted marker id cannot be read. The
// pass fails (AAM-SYS-13); it never adopts the foreign marker (rule T8) nor writes it as this install's.
func TestR1_8_UnreadableAdoptedIDNeverAdopts(t *testing.T) {
	for _, key := range []string{"adopted_marker_id:cloud", "first_run:cloud"} {
		t.Run(key, func(t *testing.T) {
			g := newPipeRig(t, pipeOpts{})
			g.tool.guard.markerStdout = `{"marker_id":"foreign"}`
			unreadableSetting(t, g.env.Paths.DB(), key)
			rows := g.occurrence("cloud", nil)
			g.run(context.Background(), rows[0])
			g.wantStatus(rows[0].ID, "FAILED", "fault", "AAM-SYS-13")
			if n := len(g.tool.steps("transfer")); n != 0 {
				t.Fatalf("sync ran %d times", n)
			}
			raw, err := sql.Open("sqlite", "file:"+g.env.Paths.DB())
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			var v string
			if err := raw.QueryRow(`SELECT value FROM settings_real WHERE "key" = 'adopted_marker_id:cloud'`).Scan(&v); err != nil || v != "m1" {
				t.Fatalf("adopted marker id = %q (%v), want m1 unchanged", v, err)
			}
		})
	}
}

// R1-7 through the real run: the year folder's only content is a folder the walk cannot list (a name ending in a
// dot, P159). The source was not measured: FAILED AAM-SRC-02, not SUCCESS nothing_to_do or "source empty".
func TestR1_7_UnlistableOnlyContentFails(t *testing.T) {
	for _, destCount := range []string{`{"count":0,"bytes":0}`, `{"count":5,"bytes":500}`} {
		t.Run(destCount, func(t *testing.T) {
			g := newPipeRig(t, pipeOpts{})
			yd := filepath.Join(g.src, "FY26-27")
			if err := os.Remove(filepath.Join(yd, "doc.txt")); err != nil {
				t.Fatal(err)
			}
			odd := `\\?\` + filepath.Join(yd, "Client A.")
			if err := os.Mkdir(odd, 0o755); err != nil {
				t.Skip(err)
			}
			if err := os.WriteFile(odd+`\real.xlsx`, []byte("data"), 0o600); err != nil {
				t.Skip(err)
			}
			g.tool.guard.sizeStdout = destCount
			rows := g.occurrence("cloud", nil)
			g.run(context.Background(), rows[0])
			g.wantStatus(rows[0].ID, "FAILED", "fault", "AAM-SRC-02")
		})
	}
}
