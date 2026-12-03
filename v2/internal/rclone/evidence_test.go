package rclone

import (
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEvidenceFirstRunReal(t *testing.T) {
	ev := realLog(t, "e1_first_run_retries1.jsonl")
	if len(ev.Errors) != 5 {
		t.Fatalf("Errors = %d, want 5: %+v", len(ev.Errors), ev.Errors)
	}
	if len(ev.Companions) != 0 || len(ev.RootErrors) != 0 || len(ev.Fatal) != 0 {
		t.Errorf("companions/root/fatal = %d/%d/%d, want 0", len(ev.Companions), len(ev.RootErrors), len(ev.Fatal))
	}
	// 2 "not deleting" lines + "Attempt 1/1 failed" + the "Failed to sync" notice
	if len(ev.Generic) != 4 || ev.Attempts != 1 {
		t.Errorf("Generic = %d (want 4), Attempts = %d (want 1)", len(ev.Generic), ev.Attempts)
	}
	if ev.Stats == nil || ev.Stats.Errors != 5 || ev.Stats.Deletes != 0 || ev.Stats.FatalError {
		t.Errorf("stats = %+v, want errors 5 deletes 0", ev.Stats)
	}
	if ev.HasFatal() || ev.HasSourceRootError() || ev.TornLast || ev.NonJSON != 0 {
		t.Errorf("fatal=%v root=%v torn=%v nonjson=%d", ev.HasFatal(), ev.HasSourceRootError(), ev.TornLast, ev.NonJSON)
	}
	objs := map[string]string{}
	for _, e := range ev.Errors {
		objs[e.Object] = e.ObjectType
	}
	for _, want := range []string{"shut", "work/locked excl.txt", "work/denied.txt", "work/range.dat"} {
		if _, ok := objs[want]; !ok {
			t.Errorf("missing error object %q in %v", want, objs)
		}
	}
	if objs["shut"] != "string" || objs["work/denied.txt"] != "*local.Object" {
		t.Errorf("objectTypes = %v", objs)
	}
	if len(ev.NASDeleted) != 0 {
		t.Errorf("deletions on a run that applied none: %v", ev.NASDeleted)
	}
}

func TestEvidenceRetries3RepeatsCollapse(t *testing.T) {
	one := realLog(t, "e1_retries1.jsonl")
	three := realLog(t, "e1_retries3.jsonl")
	if three.Attempts != 3 {
		t.Errorf("Attempts = %d, want 3", three.Attempts)
	}
	if len(three.Errors) != len(one.Errors) || len(three.Generic) < len(one.Generic) {
		t.Errorf("errors one=%d three=%d; the 3 attempts repeat the same lines and must collapse", len(one.Errors), len(three.Errors))
	}
	if !sameSet(objectsOf(one.Errors), objectsOf(three.Errors)) {
		t.Errorf("error objects differ: %v vs %v", objectsOf(one.Errors), objectsOf(three.Errors))
	}
}

func objectsOf(l []ErrLine) []string {
	var out []string
	for _, e := range l {
		out = append(out, e.Object)
	}
	return out
}

func TestEvidenceNegativeCases(t *testing.T) {
	a1 := realLog(t, "e1_neg_a_dst_held_excl.jsonl")
	if len(a1.Errors) == 0 || len(a1.Companions) == 0 {
		t.Fatalf("a1: errors %d companions %d, want both", len(a1.Errors), len(a1.Companions))
	}
	if !strings.HasPrefix(a1.Companions[0].Msg, "Not deleting source as copy failed") {
		t.Errorf("a1 companion = %q", a1.Companions[0].Msg)
	}
	a2 := realLog(t, "e1_neg_a_dst_held_shareR.jsonl")
	if len(a2.Companions) == 0 || !strings.HasPrefix(a2.Companions[0].Msg, "Couldn't delete") {
		t.Errorf("a2 companions = %+v", a2.Companions)
	}
	b := realLog(t, "e1_neg_b_versions_denied.jsonl")
	if len(b.Errors) != 0 || len(b.Companions) != 9 {
		t.Errorf("b: errors %d (want 0) companions %d (want 9, one per changed file)", len(b.Errors), len(b.Companions))
	}
	c := realLog(t, "e1_neg_c_source_missing.jsonl")
	if !c.HasSourceRootError() || len(c.Errors) != 0 {
		t.Errorf("c: root=%v errors=%d", c.HasSourceRootError(), len(c.Errors))
	}
	d := realLog(t, "e1_neg_d_main_denied.jsonl")
	if len(d.Errors) != 2 || !strings.HasPrefix(d.Errors[0].Msg, "Failed to copy: The system cannot find the file specified.") {
		t.Errorf("d: %+v", d.Errors)
	}
}

func TestEvidenceCleanRerunReal(t *testing.T) {
	ev := realLog(t, "e1_rerun_exclude.jsonl")
	if ev.ErrorLineCount() != 0 || len(ev.Generic) != 0 {
		t.Errorf("rerun has error lines: %+v %+v", ev.Errors, ev.Generic)
	}
	if ev.Stats == nil || ev.Stats.Errors != 0 || ev.Stats.Deletes != 2 {
		t.Errorf("stats = %+v, want errors 0 deletes 2", ev.Stats)
	}
	if len(ev.NASDeleted) != 2 {
		t.Errorf("NASDeleted = %v, want 2 (deleted.txt, dst/del.txt)", ev.NASDeleted)
	}
	if !cleanRun(AttemptResult{Exit: 0, Evidence: ev}) {
		t.Error("the real rerun log is not a clean run")
	}
	next := realLog(t, "e1_next_night.jsonl")
	if !cleanRun(AttemptResult{Exit: 0, Evidence: next}) {
		t.Error("the real next-night log is not a clean run")
	}
}

func TestEvidenceRenamesAndDirsReal(t *testing.T) {
	ev := realLog(t, "e2_nas_small.jsonl")
	tf := realTruth(t, "e2_nas_small.truth.json")
	if len(ev.Renames) != len(tf.R) {
		t.Fatalf("renames = %d, want %d: %+v", len(ev.Renames), len(tf.R), ev.Renames)
	}
	got := map[string]string{}
	for _, r := range ev.Renames {
		got[r.From] = r.To
	}
	for _, r := range tf.R {
		if got[r[0]] != r[1] {
			t.Errorf("rename %q -> %q not seen: %v", r[0], r[1], got)
		}
	}
	dirs := realLog(t, "e2_dirs.jsonl")
	if len(dirs.RemovedDirs) != 2 || dirs.Stats == nil || dirs.Stats.DeletedDirs != 2 {
		t.Errorf("removed dirs = %v stats %+v, want 2", dirs.RemovedDirs, dirs.Stats)
	}
	if len(ev.Copied) == 0 {
		t.Error("no Copied lines read")
	}
}

func TestEvidenceTolerant(t *testing.T) {
	good := `{"level":"error","msg":"Failed to copy: failed to open source object: x","object":"a.txt","objectType":"*local.Object"}` + "\n"
	cases := map[string]string{
		"empty":       "",
		"not json":    "hello\nworld\n",
		"torn last":   good + `{"level":"error","msg":"Failed to cop`,
		"bom":         "\xef\xbb\xbf" + good,
		"crlf":        strings.ReplaceAll(good, "\n", "\r\n"),
		"blank lines": "\n\n" + good + "\n\n",
		"null stats":  `{"level":"notice","msg":"x","stats":null}` + "\n",
		"bad stats":   `{"level":"notice","msg":"x","stats":"zzz"}` + "\n",
		"wrong types": `{"level":5,"msg":{"a":1},"object":[1]}` + "\n",
	}
	for name, in := range cases {
		ev, err := ParseRunEvidence(strings.NewReader(in))
		if err != nil {
			t.Errorf("%s: err %v", name, err)
		}
		_ = ev
	}
	ev, _ := ParseRunEvidence(strings.NewReader(cases["torn last"]))
	if !ev.TornLast || len(ev.Errors) != 1 || ev.NonJSON != 1 {
		t.Errorf("torn: torn=%v errors=%d nonjson=%d", ev.TornLast, len(ev.Errors), ev.NonJSON)
	}
	ev, _ = ParseRunEvidence(strings.NewReader(cases["bom"]))
	if len(ev.Errors) != 1 {
		t.Errorf("BOM first line: errors=%d, want 1", len(ev.Errors))
	}
	ev, _ = ParseRunEvidence(strings.NewReader(cases["crlf"]))
	if len(ev.Errors) != 1 || ev.TornLast {
		t.Errorf("CRLF: errors=%d torn=%v", len(ev.Errors), ev.TornLast)
	}
}

func TestEvidenceHugeLineIsCut(t *testing.T) {
	huge := `{"level":"error","msg":"` + strings.Repeat("x", 3*MaxLogLineBytes) + `"}` + "\n"
	ev, err := ParseRunEvidence(strings.NewReader(huge + `{"level":"error","msg":"after","object":"b"}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if ev.NonJSON != 1 || len(ev.Errors) != 1 || ev.Errors[0].Msg != "after" {
		t.Errorf("huge line: nonjson=%d errors=%+v", ev.NonJSON, ev.Errors)
	}
}

// Every prefix of every real log, and random bytes, must parse without a panic.
func TestEvidenceNeverPanics(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "real", "*.jsonl"))
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	rng := rand.New(rand.NewSource(1))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 40; i++ {
			cut := rng.Intn(len(b) + 1)
			ParseRunEvidence(bytes.NewReader(b[:cut]))
		}
		mut := append([]byte(nil), b...)
		for i := 0; i < 30; i++ {
			mut[rng.Intn(len(mut))] = byte(rng.Intn(256))
		}
		ev, _ := ParseRunEvidence(bytes.NewReader(mut))
		ClassifyDetailed(ev)
		CountDeletions(ev, KindSMB)
	}
	for i := 0; i < 300; i++ {
		b := make([]byte, rng.Intn(4000))
		rng.Read(b)
		ev, _ := ParseRunEvidence(bytes.NewReader(b))
		c := ClassifyDetailed(ev)
		DecideRerun(RerunInput{Exit: 1, Class: c})
	}
	junk := []string{`{`, `{"`, `{"stats":{`, `[]`, `null`, `{"level":"error"}`, `{"msg":"Moved into backup dir"}`, "\x00\x00", `{"stats":{"errors":"x","transferring":{}}}`}
	for _, j := range junk {
		ParseRunEvidence(strings.NewReader(j))
		ParseRunEvidence(strings.NewReader(j + "\n"))
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, os.ErrClosed }

func TestEvidenceReaderError(t *testing.T) {
	if _, err := ParseRunEvidence(failingReader{}); err == nil {
		t.Error("reader error not returned")
	}
}
