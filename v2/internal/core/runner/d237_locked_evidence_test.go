package runner_test

// D-237 (M6-C15c, spec 07 s6.8.3, 17 s6.9): the backup run writes the locked-file evidence of a
// transfer into detail_json: locked_count (distinct locked paths), locked_paths (the first
// runner.LockedPathsCap = 20) and, beyond the cap, locked.txt in the run folder with every path.
// The keys are written only when the transfer ran to its end (no spawn error, not killed); a row that
// ends before the transfer has no keys (unknown, not zero). A locked.txt write failure drops both keys.
//
// The tests use real SQLite (tempenv), the audit_dispatch target fake and a fake rclone tool whose
// Summary is built by the real rclone stderr scanner, so the case-insensitive dedupe is the real one.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
)

// d237Tool is the fake rclone tool. It returns the configured transfer outcome and remembers the run
// folder of the transfer. blockLocked makes locked.txt a directory before the transfer so the runner's
// write of locked.txt fails. versionFault makes CheckVersion fail, which ends the row before the transfer.
type d237Tool struct {
	summary      rclone.Summary
	spawnErr     error
	killed       string
	exit         int
	blockLocked  bool
	versionFault string

	runDir      string
	transferRan bool
}

func (f *d237Tool) Run(_ context.Context, req rclone.Request) (rclone.Result, error) {
	if req.Step != "transfer" {
		return rclone.Result{Exit: 0, Stats: &rclone.Stats{}}, nil
	}
	f.transferRan = true
	f.runDir = req.RunDir
	if f.blockLocked {
		if err := os.Mkdir(filepath.Join(req.RunDir, "locked.txt"), 0o700); err != nil {
			return rclone.Result{}, err
		}
	}
	return rclone.Result{
		Exit:     f.exit,
		Stats:    &rclone.Stats{},
		Summary:  f.summary,
		SpawnErr: f.spawnErr,
		Killed:   f.killed,
	}, nil
}

func (f *d237Tool) CheckVersion(_ context.Context, _ string) (string, string) {
	if f.versionFault != "" {
		return "", f.versionFault
	}
	return "v1.76.0", ""
}

// d237Summary feeds locked-file error lines through the real rclone scanner and returns its Summary.
// The scanner dedupes the object paths case-insensitively and keeps the first spelling.
func d237Summary(objects ...string) rclone.Summary {
	sc := rclone.NewScanner(nil)
	for _, o := range objects {
		sc.Feed(rclone.LogLine{Level: "error", Msg: "Failed to copy: failed to open source object: The process cannot access the file because it is being used by another process.", Object: o})
	}
	sum, _ := sc.Finish()
	return sum
}

// d237Paths returns n distinct object paths.
func d237Paths(n int) []string {
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, fmt.Sprintf("Users/docs/file-%03d.xlsx", i))
	}
	return out
}

// d237Run runs one manual backup row of cloud with the given target and fake tool, and returns the
// finished row and its decoded detail_json.
func d237Run(t *testing.T, tgt target.Target, tool *d237Tool) (*tempenv.Env, store.Run, map[string]any) {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{})
	cfg := auDispConfig(env)
	d := auDispDeps(env, &cfg, map[string]target.Target{"cloud": tgt}, &fakeNotifier{})
	d.Tool = withLog(tool)
	// Phase B: a locked path is one the program itself cannot open at the source (ARCHITECTURE s6); here every
	// candidate is locked, so the rerun skips them and the pass lists them.
	d.ProbeSource = func(string, string, bool) (bool, string) { return false, "locked" }
	r, err := runner.New(d)
	if err != nil {
		t.Fatal(err)
	}
	fg, err := r.RunForeground(context.Background(), runner.ManualRequest{Job: "backup", Target: "cloud", Actor: "cli:test"})
	if err != nil {
		t.Fatalf("RunForeground: %v", err)
	}
	if len(fg.RowIDs) != 1 {
		t.Fatalf("RunForeground rows = %v, want one backup row", fg.RowIDs)
	}
	row, err := env.DB.GetRun(context.Background(), fg.RowIDs[0])
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	detail := map[string]any{}
	if row.DetailJSON != "" {
		if err := json.Unmarshal([]byte(row.DetailJSON), &detail); err != nil {
			t.Fatalf("detail_json is not an object: %v (%q)", err, row.DetailJSON)
		}
	}
	return env, row, detail
}

// d237Strings converts a decoded JSON array to []string, failing the test when it is not an array.
func d237Strings(t *testing.T, v any) []string {
	t.Helper()
	arr, ok := v.([]any)
	if !ok {
		t.Fatalf("locked_paths = %#v, want a JSON array", v)
	}
	out := make([]string, 0, len(arr))
	for _, x := range arr {
		s, ok := x.(string)
		if !ok {
			t.Fatalf("locked_paths element %#v is not a string", x)
		}
		out = append(out, s)
	}
	return out
}

// d237Count returns a decoded numeric detail value as int.
func d237Count(t *testing.T, v any) int {
	t.Helper()
	f, ok := v.(float64)
	if !ok {
		t.Fatalf("locked_count = %#v, want a number", v)
	}
	return int(f)
}

// D-237 case 1: three locked paths are listed inline with their count and no locked.txt is written.
func TestD237_ThreeLockedPathsInlineNoFile(t *testing.T) {
	paths := []string{"Users/a.docx", "Users/b.docx", "Users/c.docx"}
	tool := &d237Tool{summary: d237Summary(paths...), exit: 1}
	tgt := &auDispTarget{name: "cloud", kind: "cloud"}
	_, row, detail := d237Run(t, tgt, tool)

	if row.Status == string(status.Queued) || row.Status == string(status.Running) {
		t.Fatalf("status = %q, want a terminal status", row.Status)
	}
	if !tool.transferRan {
		t.Fatal("transfer did not run")
	}
	if got := d237Count(t, detail["locked_count"]); got != 3 {
		t.Fatalf("locked_count = %d, want 3", got)
	}
	got := d237Strings(t, detail["locked_paths"])
	if len(got) != 3 || got[0] != paths[0] || got[1] != paths[1] || got[2] != paths[2] {
		t.Fatalf("locked_paths = %v, want %v", got, paths)
	}
	if _, err := os.Stat(filepath.Join(tool.runDir, "locked.txt")); !os.IsNotExist(err) {
		t.Fatalf("locked.txt stat err = %v, want not exist (count within cap)", err)
	}
}

// D-237 case 2: 25 distinct paths give count 25, the first 20 inline, and locked.txt with all 25.
func TestD237_TwentyFivePathsCappedWithFile(t *testing.T) {
	paths := d237Paths(25)
	tool := &d237Tool{summary: d237Summary(paths...), exit: 1}
	tgt := &auDispTarget{name: "cloud", kind: "cloud"}
	_, _, detail := d237Run(t, tgt, tool)

	if got := d237Count(t, detail["locked_count"]); got != 25 {
		t.Fatalf("locked_count = %d, want 25", got)
	}
	inline := d237Strings(t, detail["locked_paths"])
	if len(inline) != runner.LockedPathsCap || runner.LockedPathsCap != 20 {
		t.Fatalf("locked_paths len = %d (cap %d), want 20", len(inline), runner.LockedPathsCap)
	}
	for i := range inline {
		if inline[i] != paths[i] {
			t.Fatalf("locked_paths[%d] = %q, want %q", i, inline[i], paths[i])
		}
	}

	raw, err := os.ReadFile(filepath.Join(tool.runDir, "locked.txt"))
	if err != nil {
		t.Fatalf("read locked.txt: %v", err)
	}
	want := ""
	for _, p := range paths {
		want += p + "\n"
	}
	if string(raw) != want {
		t.Fatalf("locked.txt = %q, want %d lines one per path", string(raw), len(paths))
	}
}

// D-237 cap boundary: exactly LockedPathsCap paths are all inline and locked.txt is not written.
func TestD237_ExactlyCapPathsInlineNoFile(t *testing.T) {
	paths := d237Paths(runner.LockedPathsCap)
	tool := &d237Tool{summary: d237Summary(paths...), exit: 1}
	tgt := &auDispTarget{name: "cloud", kind: "cloud"}
	_, _, detail := d237Run(t, tgt, tool)

	if got := d237Count(t, detail["locked_count"]); got != runner.LockedPathsCap {
		t.Fatalf("locked_count = %d, want %d", got, runner.LockedPathsCap)
	}
	if got := d237Strings(t, detail["locked_paths"]); len(got) != runner.LockedPathsCap {
		t.Fatalf("locked_paths len = %d, want %d", len(got), runner.LockedPathsCap)
	}
	if _, err := os.Stat(filepath.Join(tool.runDir, "locked.txt")); !os.IsNotExist(err) {
		t.Fatalf("locked.txt stat err = %v, want not exist at the cap", err)
	}
}

// D-237 case 3: a transfer that ran to its end with no locked file has locked_count 0 and an empty
// locked_paths array, both present.
func TestD237_ZeroLockedWritesZeroAndEmptyList(t *testing.T) {
	tool := &d237Tool{summary: d237Summary(), exit: 0}
	tgt := &auDispTarget{name: "cloud", kind: "cloud"}
	_, _, detail := d237Run(t, tgt, tool)

	if !tool.transferRan {
		t.Fatal("transfer did not run")
	}
	v, ok := detail["locked_count"]
	if !ok {
		t.Fatal("locked_count missing, want 0 for a transfer that ran to its end")
	}
	if got := d237Count(t, v); got != 0 {
		t.Fatalf("locked_count = %d, want 0", got)
	}
	lp, ok := detail["locked_paths"]
	if !ok {
		t.Fatal("locked_paths missing, want an empty array")
	}
	if got := d237Strings(t, lp); len(got) != 0 {
		t.Fatalf("locked_paths = %v, want empty", got)
	}
}

// D-237 case 4: rows that end before the transfer, or whose transfer did not run to its end, have
// neither locked_count nor locked_paths in detail_json.
func TestD237_RowsEndingBeforeTransferHaveNoKeys(t *testing.T) {
	cases := []struct {
		name        string
		tool        *d237Tool
		tgt         target.Target
		wantRunDone bool // true when the transfer step was reached (rclone Run called)
	}{
		{
			name:        "prepare failure",
			tool:        &d237Tool{summary: d237Summary("Users/a.docx"), exit: 1},
			tgt:         &auDispTarget{name: "cloud", kind: "cloud", prepareErr: errors.New("prepare refused")},
			wantRunDone: false,
		},
		{
			name:        "version check fault",
			tool:        &d237Tool{summary: d237Summary("Users/a.docx"), exit: 1, versionFault: "AAM-SYS-13"},
			tgt:         &auDispTarget{name: "cloud", kind: "cloud"},
			wantRunDone: false,
		},
		{
			name:        "spawn error",
			tool:        &d237Tool{summary: d237Summary("Users/a.docx"), exit: 1, spawnErr: errors.New("exec: not found")},
			tgt:         &auDispTarget{name: "cloud", kind: "cloud"},
			wantRunDone: true,
		},
		{
			name:        "killed by stall",
			tool:        &d237Tool{summary: d237Summary("Users/a.docx"), exit: 1, killed: "stall"},
			tgt:         &auDispTarget{name: "cloud", kind: "cloud"},
			wantRunDone: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, row, detail := d237Run(t, tc.tgt, tc.tool)
			if row.Status == string(status.Queued) || row.Status == string(status.Running) {
				t.Fatalf("status = %q, want a terminal status", row.Status)
			}
			if tc.tool.transferRan != tc.wantRunDone {
				t.Fatalf("transfer ran = %v, want %v", tc.tool.transferRan, tc.wantRunDone)
			}
			if tc.wantRunDone {
				// The transfer-end detail write must have happened, so the absent keys are the D-237 rule
				// and not an empty detail.
				if _, ok := detail["exit_code"]; !ok {
					t.Fatal("exit_code missing: the transfer-end detail was not written")
				}
			}
			if _, ok := detail["locked_count"]; ok {
				t.Fatalf("locked_count present = %v, want absent (unknown, not zero)", detail["locked_count"])
			}
			if _, ok := detail["locked_paths"]; ok {
				t.Fatalf("locked_paths present = %v, want absent", detail["locked_paths"])
			}
		})
	}
}

// D-237 case 5: locked paths are deduped case-insensitively by the rclone scanner; the runner records
// the deduped count and keeps the first spelling.
func TestD237_CaseInsensitiveDedupe(t *testing.T) {
	sum := d237Summary("Users/Docs/A.xlsx", "users/docs/a.XLSX", "Users/Docs/B.xlsx", "USERS/DOCS/b.xlsx", "Users/Docs/C.xlsx")
	tool := &d237Tool{summary: sum, exit: 1}
	tgt := &auDispTarget{name: "cloud", kind: "cloud"}
	_, _, detail := d237Run(t, tgt, tool)

	if got := d237Count(t, detail["locked_count"]); got != 3 {
		t.Fatalf("locked_count = %d, want 3 distinct paths", got)
	}
	got := d237Strings(t, detail["locked_paths"])
	want := []string{"Users/Docs/A.xlsx", "Users/Docs/B.xlsx", "Users/Docs/C.xlsx"}
	if len(got) != len(want) {
		t.Fatalf("locked_paths = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("locked_paths[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// D-237 case 6: when locked.txt cannot be written, both locked_count and locked_paths are dropped, and
// the rest of the row (exit_code, deletes_held) is still recorded.
func TestD237_LockedFileWriteFailureDropsBothKeys(t *testing.T) {
	tool := &d237Tool{summary: d237Summary(d237Paths(25)...), exit: 1, blockLocked: true}
	tgt := &auDispTarget{name: "cloud", kind: "cloud"}
	_, _, detail := d237Run(t, tgt, tool)

	if !tool.transferRan {
		t.Fatal("transfer did not run")
	}
	if _, ok := detail["locked_count"]; ok {
		t.Fatalf("locked_count present = %v, want dropped on write failure", detail["locked_count"])
	}
	if _, ok := detail["locked_paths"]; ok {
		t.Fatalf("locked_paths present = %v, want dropped on write failure", detail["locked_paths"])
	}
	if _, ok := detail["exit_code"]; !ok {
		t.Fatal("exit_code missing, the rest of the detail must still be recorded")
	}
}
