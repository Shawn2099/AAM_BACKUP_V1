package rclone

import (
	"sort"
	"testing"

	"aam/internal/core/status"
)

// #61 and #62 on the real log (testdata/real/l1_bad_names_nas.jsonl): a file and a folder whose names hold a lone
// surrogate fail at the source, and the NAS share refuses the final rename of a file named NUL. All three are bad
// names: candidates marked Unsupported (no probe, not locked files), the rerun is allowed without probe results,
// and the pass ends SKIPPED_FILES with the three named. CON.txt copied and is not touched.
func TestL1BadNamesRealLog(t *testing.T) {
	ev := realLog(t, "l1_bad_names_nas.jsonl")
	c := ClassifyDetailed(ev)
	if len(c.Unknown) != 0 || len(c.DestCompanion) != 0 || c.StatsGap {
		t.Fatalf("unknown=%v dest=%v gap=%v %s", c.Unknown, c.DestCompanion, c.StatsGap, c.StatsGapDetail)
	}
	var got []string
	for _, cand := range c.Candidates {
		if !cand.Unsupported {
			t.Errorf("candidate %q not marked unsupported", cand.Path)
		}
		got = append(got, string(cand.Kind)+":"+cand.Path)
	}
	sort.Strings(got)
	want := []string{"file:NUL", "file:a\uFFFD\uFFFD\uFFFDb.txt", "folder:d\uFFFD\uFFFD\uFFFDr"}
	if !sameSet(got, want) {
		t.Fatalf("candidates %q, want %q", got, want)
	}
	if c.CappedCount() != 0 {
		t.Errorf("bad names count toward the cap: %d", c.CappedCount())
	}

	dec := DecideRerun(RerunInput{Exit: 1, Class: c})
	if !dec.Allowed || len(dec.Exclude) != 3 {
		t.Fatalf("decision %+v", dec)
	}
	list, err := BuildExcludeList(dec.Exclude)
	if err != nil {
		t.Fatal(err)
	}
	if string(list) != "/NUL\n/a\uFFFD\uFFFD\uFFFDb.txt\n/d\uFFFD\uFFFD\uFFFDr/**\n" {
		t.Errorf("exclude list %q", list)
	}
	second := AttemptResult{Exit: 0, Evidence: Evidence{Stats: &Stats{}}}
	out := ClassifyPass(PassInput{First: AttemptResult{Exit: 1, Evidence: ev}, Rerun: dec, Second: &second})
	if out.Status != status.SkippedFiles || len(out.Skipped) != 3 {
		t.Fatalf("pass %+v", out)
	}
}

// deviceNameRename takes only the NAS rename refusal of a bare device name whose path the message names; every
// other rename failure stays an unknown error, so a name that copies today is never skipped (plan risk 13).
func TestL1DeviceNameRename(t *testing.T) {
	const msgNUL = `partial file rename failed: CreateFile \\?\UNC\nas\aam_nas\FY26-27\WeirdNames\NUL: Access is denied.`
	cases := []struct {
		name, level, msg, object string
		want                     string // "" = not matched
	}{
		{"real line, nested", "error", msgNUL, "WeirdNames/NUL.b5cf14f1.aampartial", "WeirdNames/NUL"},
		{"other language", "error", `partial file rename failed: CreateFile \\?\UNC\nas\s\com1: Zugriff verweigert.`, "com1.0a1b2c3d.aampartial", "com1"},
		{"device name with extension", "error", `partial file rename failed: CreateFile \\?\UNC\nas\s\CON.txt: Access is denied.`, "CON.txt.0a1b2c3d.aampartial", ""},
		{"normal name", "error", `partial file rename failed: CreateFile \\?\UNC\nas\s\Ledger.xlsx: Access is denied.`, "Ledger.xlsx.0a1b2c3d.aampartial", ""},
		{"message names another path", "error", `partial file rename failed: CreateFile \\?\UNC\nas\s\Other\NUL: Access is denied.`, "WeirdNames/NUL.b5cf14f1.aampartial", ""},
		{"object without partial suffix", "error", msgNUL, "WeirdNames/NUL", ""},
		{"rclone default suffix", "error", msgNUL, "WeirdNames/NUL.b5cf14f1.partial", ""},
		{"not an error line", "info", msgNUL, "WeirdNames/NUL.b5cf14f1.aampartial", ""},
		{"another message", "error", "Failed to copy: " + msgNUL, "WeirdNames/NUL.b5cf14f1.aampartial", ""},
	}
	for _, c := range cases {
		got, ok := deviceNameRename(ErrLine{Level: c.level, Msg: c.msg, Object: c.object})
		if ok != (c.want != "") || got != c.want {
			t.Errorf("%s: deviceNameRename = %q, %v; want %q", c.name, got, ok, c.want)
		}
	}

	// Through ClassifyDetailed: the NUL line is a candidate under its real path; a normal rename failure is unknown.
	ev := Evidence{Stats: &Stats{Errors: 2}, Errors: []ErrLine{
		{Level: "error", Msg: msgNUL, Object: "WeirdNames/NUL.b5cf14f1.aampartial"},
		{Level: "error", Msg: `partial file rename failed: CreateFile \\?\UNC\nas\s\Ledger.xlsx: Access is denied.`, Object: "Ledger.xlsx.0a1b2c3d.aampartial"},
	}}
	c := ClassifyDetailed(ev)
	if len(c.Candidates) != 1 || c.Candidates[0].Path != "WeirdNames/NUL" || !c.Candidates[0].Unsupported || c.Candidates[0].Kind != SkipFile {
		t.Errorf("candidates %+v", c.Candidates)
	}
	if len(c.Unknown) != 1 || c.Unknown[0].Object != "Ledger.xlsx.0a1b2c3d.aampartial" {
		t.Errorf("unknown %+v", c.Unknown)
	}
}
