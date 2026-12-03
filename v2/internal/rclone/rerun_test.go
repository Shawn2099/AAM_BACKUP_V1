package rclone

import (
	"fmt"
	"strings"
	"testing"
)

func ev(lines ...string) Evidence {
	e, _ := ParseRunEvidence(strings.NewReader(strings.Join(lines, "\n") + "\n"))
	return e
}

func errLine(msg, obj, typ string) string {
	return fmt.Sprintf(`{"level":"error","msg":%q,"object":%q,"objectType":%q}`, msg, obj, typ)
}

const statsErrs = `{"level":"notice","msg":"stats","stats":{"errors":%d}}`

func TestClassifySourceErrorsRealFirstRun(t *testing.T) {
	e := realLog(t, "e1_first_run_retries1.jsonl")
	cands, unknown := ClassifySourceErrors(e)
	if len(unknown) != 0 {
		t.Fatalf("unknown = %+v", unknown)
	}
	kinds := map[string]SkipKind{}
	for _, c := range cands {
		kinds[c.Path] = c.Kind
	}
	if len(cands) != 5 || kinds["shut"] != SkipFolder || kinds["work/denied.txt"] != SkipFile ||
		kinds["work/range.dat"] != SkipFile || kinds["work/locked excl.txt"] != SkipFile {
		t.Fatalf("candidates = %+v", cands)
	}
	d := ClassifyDetailed(e)
	if d.StatsGap {
		t.Errorf("stats gap: %s", d.StatsGapDetail)
	}
}

func TestClassifySourceErrorsNegativesReal(t *testing.T) {
	for _, tc := range []struct {
		file          string
		wantCands     int
		wantCompanion bool
	}{
		{"e1_neg_a_dst_held_excl.jsonl", 0, true}, // same text as a source error, but a companion line says destination
		{"e1_neg_a_dst_held_shareR.jsonl", 0, false},
		{"e1_neg_b_versions_denied.jsonl", 0, false},
		{"e1_neg_c_source_missing.jsonl", 0, false},
		{"e1_neg_d_main_denied.jsonl", 0, false},
	} {
		e := realLog(t, tc.file)
		c := ClassifyDetailed(e)
		if len(c.Candidates) != tc.wantCands {
			t.Errorf("%s: candidates = %+v, want %d", tc.file, c.Candidates, tc.wantCands)
		}
		if (len(c.DestCompanion) > 0) != tc.wantCompanion {
			t.Errorf("%s: dest companion lines = %+v", tc.file, c.DestCompanion)
		}
		cands, unknown := ClassifySourceErrors(e)
		if len(cands) != 0 {
			t.Errorf("%s: ClassifySourceErrors candidates = %+v", tc.file, cands)
		}
		if len(unknown) == 0 {
			t.Errorf("%s: nothing in unknown; the destination trouble must be visible", tc.file)
		}
	}
}

func TestClassifySourceErrorsMessages(t *testing.T) {
	root := `\\?\C:\snap\src`
	for _, tc := range []struct {
		name string
		msg  string
		obj  string
		typ  string
		kind SkipKind
		ok   bool
	}{
		{"open source", "Failed to copy: failed to open source object: The process cannot access the file because it is being used by another process.", "a/b.txt", "*local.Object", SkipFile, true},
		{"denied", "Failed to copy: failed to open source object: Access is denied.", "a.txt", "*local.Object", SkipFile, true},
		{"read under root", `Failed to copy: read \\?\C:\snap\src\work\range.dat: The process cannot access the file because another process has locked a portion of the file.`, "work/range.dat", "*local.Object", SkipFile, true},
		{"read under root, slash form", `Failed to copy: read //?/C:/snap/src/work/range.dat: x`, "work/range.dat", "*local.Object", SkipFile, true},
		{"read under another root", `Failed to copy: read \\?\D:\nas\dst\work\range.dat: x`, "work/range.dat", "*local.Object", "", false},
		{"read path not ending with object", `Failed to copy: read \\?\C:\snap\src\other.dat: x`, "work/range.dat", "*local.Object", "", false},
		{"src hash", "Failed to calculate src hash: open x: Access is denied.", "h.txt", "*local.Object", SkipFile, true},
		{"open directory", `failed to open directory "shut": open C:\x\shut: Access is denied.`, "shut", "string", SkipFolder, true},
		{"read source directory", "error reading source directory: x", "dir", "string", SkipFolder, true},
		{"no object", "Failed to copy: failed to open source object: Access is denied.", "", "*local.Object", "", false},
		{"other copy error", "Failed to copy: The system cannot find the file specified.", "n.txt", "*local.Object", "", false},
		{"other copy error 2", "Failed to copy: no space left on device", "n.txt", "*local.Object", "", false},
		{"network", "Failed to copy: connection reset by peer", "n.txt", "*local.Object", "", false},
		{"empty msg", "", "n.txt", "", "", false},
	} {
		e := ev(errLine(tc.msg, tc.obj, tc.typ), fmt.Sprintf(statsErrs, 1))
		e.SourceRoot = root
		c := ClassifyDetailed(e)
		if tc.ok {
			if len(c.Candidates) != 1 || c.Candidates[0].Kind != tc.kind || c.Candidates[0].Path != tc.obj || len(c.Unknown) != 0 {
				t.Errorf("%s: %+v", tc.name, c)
			}
		} else if len(c.Candidates) != 0 || len(c.Unknown) != 1 {
			t.Errorf("%s: want 1 unknown, got %+v", tc.name, c)
		}
	}
	// An empty SourceRoot falls back to "path ends with the object"; the probe is then the guard.
	e := ev(errLine(`Failed to copy: read \\?\X:\any\work\range.dat: x`, "work/range.dat", "*local.Object"), fmt.Sprintf(statsErrs, 1))
	if c := ClassifyDetailed(e); len(c.Candidates) != 1 {
		t.Errorf("no source root: %+v", c)
	}
}

func TestClassifyCompanionRules(t *testing.T) {
	srcMsg := "Failed to copy: failed to open source object: The process cannot access the file because it is being used by another process."
	for _, comp := range []string{"Not deleting source as copy failed: x", "Couldn't move: mkdir x", "Couldn't delete: remove x"} {
		// companion for the same object, in either case of letters
		e := ev(errLine(srcMsg, "dst/over.txt", "*local.Object"), errLine(comp, "DST/Over.txt", "*local.Object"), fmt.Sprintf(statsErrs, 2))
		c := ClassifyDetailed(e)
		if len(c.Candidates) != 0 || len(c.DestCompanion) != 1 || len(c.Unknown) != 0 {
			t.Errorf("%q: %+v", comp, c)
		}
		// companion for another object: that object is unexplained destination trouble
		e = ev(errLine(srcMsg, "a.txt", "*local.Object"), errLine(comp, "b.txt", "*local.Object"), fmt.Sprintf(statsErrs, 2))
		c = ClassifyDetailed(e)
		if len(c.Candidates) != 1 || len(c.Unknown) != 1 {
			t.Errorf("%q orphan: %+v", comp, c)
		}
	}
}

func TestClassifyStatsGap(t *testing.T) {
	srcMsg := "Failed to copy: failed to open source object: Access is denied."
	if c := ClassifyDetailed(ev(errLine(srcMsg, "a", "x"))); !c.StatsGap {
		t.Error("no stats object must be a gap")
	}
	if c := ClassifyDetailed(ev(errLine(srcMsg, "a", "x"), fmt.Sprintf(statsErrs, 3))); !c.StatsGap {
		t.Error("stats.errors 3 with 1 error line must be a gap")
	}
	if c := ClassifyDetailed(ev(errLine(srcMsg, "a", "x"), fmt.Sprintf(statsErrs, 1))); c.StatsGap {
		t.Errorf("1 and 1: %s", c.StatsGapDetail)
	}
}

// ---- DecideRerun ----

// goodInput is an input that allows the rerun: two candidates, probes unreadable.
func goodInput() RerunInput {
	return RerunInput{
		Exit: 1,
		Class: Classification{Candidates: []SkipCandidate{
			{Path: "work/a.txt", Kind: SkipFile}, {Path: "shut", Kind: SkipFolder},
		}},
		SnapshotInUse: true, SnapshotStillExists: true,
		Probes: []ProbeResult{{"work/a.txt", false}, {"shut", false}},
	}
}

// mutations break exactly one condition each, and name the reason code expected for it.
var rerunMutations = []struct {
	reason string
	apply  func(in *RerunInput)
}{
	{ReasonExitCode, func(in *RerunInput) { in.Exit = 3 }},
	{ReasonFatal, func(in *RerunInput) { in.Fatal = true }},
	{ReasonUnknownError, func(in *RerunInput) { in.Class.Unknown = []ErrLine{{Msg: "weird"}} }},
	{ReasonRootError, func(in *RerunInput) { in.SourceRootError = true }},
	{ReasonSnapshotGone, func(in *RerunInput) { in.SnapshotStillExists = false }},
	{ReasonDestCompanion, func(in *RerunInput) { in.Class.DestCompanion = []ErrLine{{Msg: "x"}} }},
	{ReasonProbeReadable, func(in *RerunInput) { in.Probes[0].Readable = true }},
	{ReasonOverCap, func(in *RerunInput) { in.Cap = 1 }},
	{ReasonNoCandidates, func(in *RerunInput) { in.Class.Candidates = nil; in.Probes = nil }},
	{ReasonAlreadyRerun, func(in *RerunInput) { in.AlreadyRerun = true }},
}

func deepCopy(in RerunInput) RerunInput {
	in.Class.Candidates = append([]SkipCandidate(nil), in.Class.Candidates...)
	in.Probes = append([]ProbeResult(nil), in.Probes...)
	return in
}

func TestDecideRerunAllowed(t *testing.T) {
	d := DecideRerun(goodInput())
	if !d.Allowed || d.Reason != "" || len(d.Exclude) != 2 || len(d.Refused) != 0 {
		t.Fatalf("decision = %+v", d)
	}
	if len(d.Conditions) != len(rerunConditionOrder) {
		t.Fatalf("conditions = %d, want %d", len(d.Conditions), len(rerunConditionOrder))
	}
	for _, c := range d.Conditions {
		if !c.OK || c.Value == "" {
			t.Errorf("condition %+v", c)
		}
	}
}

func TestDecideRerunEachConditionAlone(t *testing.T) {
	for _, m := range rerunMutations {
		in := deepCopy(goodInput())
		m.apply(&in)
		d := DecideRerun(in)
		if d.Allowed || d.Reason != m.reason || len(d.Exclude) != 0 {
			t.Errorf("%s: allowed=%v reason=%q exclude=%d", m.reason, d.Allowed, d.Reason, len(d.Exclude))
		}
		failed := 0
		for _, c := range d.Conditions {
			if !c.OK {
				failed++
				if c.Code != m.reason {
					t.Errorf("%s: unexpected failing condition %s", m.reason, c.Code)
				}
			}
		}
		if failed != 1 {
			t.Errorf("%s: %d conditions failed, want 1", m.reason, failed)
		}
		if !d.Failed(m.reason) {
			t.Errorf("%s: Failed() = false", m.reason)
		}
	}
}

func TestDecideRerunPairs(t *testing.T) {
	order := map[string]int{}
	for i, c := range rerunConditionOrder {
		order[c] = i
	}
	for i := 0; i < len(rerunMutations); i++ {
		for j := i + 1; j < len(rerunMutations); j++ {
			a, b := rerunMutations[i], rerunMutations[j]
			in := deepCopy(goodInput())
			a.apply(&in)
			b.apply(&in)
			d := DecideRerun(in)
			if d.Allowed {
				t.Errorf("%s + %s: allowed", a.reason, b.reason)
				continue
			}
			want := a.reason
			if order[b.reason] < order[a.reason] {
				want = b.reason
			}
			// no_candidates + probe: the probes list went away with the candidates; both still fail or pass sanely
			if d.Reason != want {
				t.Errorf("%s + %s: reason %q, want %q (first in order)", a.reason, b.reason, d.Reason, want)
			}
			if len(d.Exclude) != 0 {
				t.Errorf("%s + %s: exclude not empty", a.reason, b.reason)
			}
		}
	}
}

func TestDecideRerunDetails(t *testing.T) {
	// exit codes: only 1, 4, 5, 6 can lead to a rerun; 3, 7, 10 are named by the rule; the rest fail safe.
	for exit := 0; exit <= 20; exit++ {
		in := goodInput()
		in.Exit = exit
		want := exit == 1 || exit == 4 || exit == 5 || exit == 6
		if got := DecideRerun(in).Allowed; got != want {
			t.Errorf("exit %d: allowed=%v want %v", exit, got, want)
		}
	}
	// cap: 200 default; exactly 200 passes, 201 fails; Cap 0 = default
	for n, want := range map[int]bool{1: true, 200: true, 201: false} {
		in := goodInput()
		in.Class.Candidates, in.Probes = nil, nil
		for i := 0; i < n; i++ {
			p := fmt.Sprintf("f%d.txt", i)
			in.Class.Candidates = append(in.Class.Candidates, SkipCandidate{Path: p, Kind: SkipFile})
			in.Probes = append(in.Probes, ProbeResult{p, false})
		}
		d := DecideRerun(in)
		if d.Allowed != want || (!want && d.Reason != ReasonOverCap) {
			t.Errorf("%d candidates: allowed=%v reason=%q", n, d.Allowed, d.Reason)
		}
	}
	// no snapshot in use: SnapshotStillExists is irrelevant
	in := goodInput()
	in.SnapshotInUse, in.SnapshotStillExists = false, false
	if !DecideRerun(in).Allowed {
		t.Error("no snapshot in use must not block")
	}
	// a missing probe result counts as readable (fail safe) and is named
	in = goodInput()
	in.Probes = in.Probes[:1]
	d := DecideRerun(in)
	if d.Allowed || d.Reason != ReasonProbeReadable || len(d.Refused) != 1 || d.Refused[0].Path != "shut" {
		t.Errorf("missing probe: %+v", d)
	}
	if v := condValue(d, ReasonProbeReadable); !strings.Contains(v, "no probe result") {
		t.Errorf("trace value = %q", v)
	}
	// a readable probe refuses that path and names it in the trace
	in = goodInput()
	in.Probes[1].Readable = true
	d = DecideRerun(in)
	if d.Allowed || len(d.Refused) != 1 || !strings.Contains(condValue(d, ReasonProbeReadable), "shut") {
		t.Errorf("readable probe: %+v", d)
	}
	// stats gap counts as unknown
	in = goodInput()
	in.Class.StatsGap, in.Class.StatsGapDetail = true, "no stats object in the log"
	if d := DecideRerun(in); d.Allowed || d.Reason != ReasonUnknownError || !strings.Contains(condValue(d, ReasonUnknownError), "no stats") {
		t.Errorf("stats gap: %+v", d)
	}
	// the zero value never allows
	if DecideRerun(RerunInput{}).Allowed {
		t.Error("zero input allowed")
	}
}

func condValue(d RerunDecision, code string) string {
	for _, c := range d.Conditions {
		if c.Code == code {
			return c.Value
		}
	}
	return ""
}

// The decision chain on the real logs: the proven case is allowed only when the probes fail; every negative
// case of the experiment is refused even when the probe says "unreadable" for every candidate.
func TestDecideRerunRealLogs(t *testing.T) {
	build := func(file string, exit int, unreadable bool) RerunDecision {
		e := realLog(t, file)
		c := ClassifyDetailed(e)
		in := RerunInput{Exit: exit, Fatal: e.HasFatal(), Class: c, SourceRootError: e.HasSourceRootError(), SnapshotInUse: true, SnapshotStillExists: true}
		for _, cand := range c.Candidates {
			in.Probes = append(in.Probes, ProbeResult{cand.Path, !unreadable})
		}
		return DecideRerun(in)
	}
	if d := build("e1_first_run_retries1.jsonl", 1, true); !d.Allowed || len(d.Exclude) != 5 {
		t.Errorf("first run, probes unreadable: %+v", d)
	}
	if d := build("e1_first_run_retries1.jsonl", 1, false); d.Allowed || d.Reason != ReasonProbeReadable {
		t.Errorf("first run, probes readable: %+v", d)
	}
	for file, tc := range map[string]struct {
		exit   int
		reason string
	}{
		"e1_neg_a_dst_held_excl.jsonl":   {1, ReasonDestCompanion},
		"e1_neg_a_dst_held_shareR.jsonl": {1, ReasonUnknownError},
		"e1_neg_b_versions_denied.jsonl": {1, ReasonUnknownError},
		"e1_neg_c_source_missing.jsonl":  {3, ReasonExitCode},
		"e1_neg_d_main_denied.jsonl":     {1, ReasonUnknownError},
		"e1_rerun_exclude.jsonl":         {0, ReasonExitCode},
		"e2_nas_cut.jsonl":               {10, ReasonExitCode},
		"e1_next_night.jsonl":            {0, ReasonExitCode},
	} {
		for _, unreadable := range []bool{true, false} {
			d := build(file, tc.exit, unreadable)
			if d.Allowed {
				t.Errorf("%s (probes unreadable=%v): allowed", file, unreadable)
			}
			if !d.Failed(tc.reason) {
				t.Errorf("%s: condition %s did not fail: %+v", file, tc.reason, d.Conditions)
			}
		}
	}
	// a1: dest_companion is what stops the real source-looking line, not luck
	if d := build("e1_neg_a_dst_held_excl.jsonl", 1, true); !d.Failed(ReasonDestCompanion) {
		t.Errorf("a1: dest_companion not failed: %+v", d.Conditions)
	}
	if d := build("e1_neg_c_source_missing.jsonl", 3, true); !d.Failed(ReasonRootError) || !d.Failed(ReasonNoCandidates) {
		t.Errorf("c: %+v", d.Conditions)
	}
}
