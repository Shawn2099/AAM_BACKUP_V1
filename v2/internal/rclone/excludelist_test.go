package rclone

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// globMatch is a small model of rclone's filter glob (fs/filter/glob.go): `*` any run without '/', `**` any
// run, `?` one character except '/', `[...]` a class, `{a,b}` alternatives, `\x` the literal x. A rule with
// a leading '/' is anchored at the root; without it the rule matches at any depth. It is only used here to
// show that the escaped rules match the file they name and not its look-alikes.
func globMatch(rule, path string, ignoreCase bool) bool {
	re := globRegexp(rule)
	if ignoreCase {
		re = "(?i)" + re
	}
	return regexp.MustCompile(re).MatchString(path)
}

func globRegexp(rule string) string {
	var b strings.Builder
	anchored := strings.HasPrefix(rule, "/")
	rule = strings.TrimPrefix(rule, "/")
	if anchored {
		b.WriteString("^")
	} else {
		b.WriteString("(^|/)")
	}
	rs := []rune(rule)
	inBrace, inClass := 0, false
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case inClass:
			if c == ']' {
				inClass = false
			}
			b.WriteRune(c)
		case c == '\\' && i+1 < len(rs):
			i++
			b.WriteString(regexp.QuoteMeta(string(rs[i])))
		case c == '*':
			if i+1 < len(rs) && rs[i+1] == '*' {
				i++
				b.WriteString(".*")
			} else {
				b.WriteString("[^/]*")
			}
		case c == '?':
			b.WriteString("[^/]")
		case c == '[':
			inClass = true
			b.WriteString("[")
			if i+1 < len(rs) && rs[i+1] == '!' {
				i++
				b.WriteString("^")
			}
		case c == '{':
			inBrace++
			b.WriteString("(?:")
		case c == '}' && inBrace > 0:
			inBrace--
			b.WriteString(")")
		case c == ',' && inBrace > 0:
			b.WriteString("|")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return b.String()
}

func lines(b []byte) []string {
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func TestBuildExcludeListShape(t *testing.T) {
	out, err := BuildExcludeList([]SkipCandidate{
		{Path: "work/locked excl.txt", Kind: SkipFile},
		{Path: "shut", Kind: SkipFolder},
		{Path: "work/denied.txt", Kind: SkipFile},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "/shut/**\n/work/denied.txt\n/work/locked excl.txt\n"
	if string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}
	if bytes.HasPrefix(out, []byte{0xEF, 0xBB, 0xBF}) || bytes.Contains(out, []byte("\r")) {
		t.Error("BOM or CR in output")
	}
}

func TestBuildExcludeListEscapingNamesFromExperiment(t *testing.T) {
	mal := "മലയാളം/ഫയല് [2].txt"
	cases := []struct {
		path  string
		kind  SkipKind
		rule  string
		decoy []string // names an unescaped pattern would swallow, which must not match
	}{
		{"a[1] {x,y}.txt", SkipFile, `/a\[1\] \{x,y\}.txt`, []string{"a1 x.txt", "a1 y.txt"}},
		{"{{d}}", SkipFolder, `/\{\{d\}\}/**`, []string{"d/x", "d"}},
		{"# ; (e)+^$", SkipFile, `/# ; (e)+^$`, nil},
		{mal, SkipFile, "/മലയാളം/ഫയല് \\[2\\].txt", []string{"മലയാളം/ഫയല് 2.txt"}},
		{"star*.txt", SkipFile, `/star\*.txt`, []string{"starX.txt", "star.txt"}},
		{"q?.txt", SkipFile, `/q\?.txt`, []string{"qa.txt"}},
		{`odd`, SkipFile, `/odd`, nil},
	}
	for _, tc := range cases {
		out, err := BuildExcludeList([]SkipCandidate{{Path: tc.path, Kind: tc.kind}})
		if err != nil {
			t.Errorf("%q: %v", tc.path, err)
			continue
		}
		got := lines(out)
		if len(got) != 1 || got[0] != tc.rule {
			t.Errorf("%q: rule %q, want %q", tc.path, got, tc.rule)
			continue
		}
		target := tc.path
		if tc.kind == SkipFolder {
			target = tc.path + "/inside.txt"
		}
		if !globMatch(got[0], target, true) || !globMatch(got[0], target, false) {
			t.Errorf("%q: rule %q does not match the path itself", tc.path, got[0])
		}
		unescaped := "/" + tc.path
		if tc.kind == SkipFolder {
			unescaped += "/**"
		}
		for _, d := range tc.decoy {
			if globMatch(got[0], d, true) {
				t.Errorf("%q: escaped rule %q swallows decoy %q", tc.path, got[0], d)
			}
			if tc.kind == SkipFile && !globMatch(unescaped, d, true) {
				t.Logf("note: unescaped %q does not match decoy %q in the model", unescaped, d)
			}
		}
	}
	// the unescaped pattern really would swallow the decoys (so the decoys are meaningful)
	if !globMatch("/a[1] {x,y}.txt", "a1 x.txt", false) {
		t.Error("model: unescaped a[1] {x,y}.txt should match a1 x.txt")
	}
	if !globMatch("/star*.txt", "starX.txt", false) {
		t.Error("model: unescaped star*.txt should match starX.txt")
	}
}

func TestBuildExcludeListRealExperimentFile(t *testing.T) {
	// The exclude list of the local experiment, rebuilt from its first-run log, equals the file the experiment used
	// (same set of rules; the experiment wrote CRLF and its own order).
	e := realLog(t, "e1_first_run_retries1.jsonl")
	cands, _ := ClassifySourceErrors(e)
	out, err := BuildExcludeList(cands)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "real", "e1_excludes.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")), "\n")
	if !sameSet(lines(out), want) {
		t.Errorf("rules differ:\n got %q\nwant %q", lines(out), want)
	}
}

func TestBuildExcludeListDedupeCoverOrder(t *testing.T) {
	in := []SkipCandidate{
		{Path: "b.txt", Kind: SkipFile},
		{Path: "dir/sub/x.txt", Kind: SkipFile},
		{Path: "Dir", Kind: SkipFolder},
		{Path: "b.txt", Kind: SkipFile},
		{Path: "dir/y", Kind: SkipFolder},
		{Path: "dirx/z.txt", Kind: SkipFile}, // not below "dir"
		{Path: "/a.txt", Kind: SkipFile},     // a leading slash is tolerated
	}
	out, err := BuildExcludeList(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/Dir/**", "/a.txt", "/b.txt", "/dirx/z.txt"}
	// "Dir" sorts before "a.txt" (byte order), and covers dir/...
	if got := lines(out); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q want %q", got, want)
	}
	// deterministic: any input order gives the same bytes
	rev := make([]SkipCandidate, len(in))
	for i := range in {
		rev[len(in)-1-i] = in[i]
	}
	out2, _ := BuildExcludeList(rev)
	if !bytes.Equal(out, out2) {
		t.Errorf("order dependent: %q vs %q", out, out2)
	}
	// a file and a folder of the same name are both kept
	out3, _ := BuildExcludeList([]SkipCandidate{{Path: "x", Kind: SkipFolder}, {Path: "x", Kind: SkipFile}})
	if got := lines(out3); len(got) != 2 {
		t.Errorf("file+folder: %q", got)
	}
}

func TestBuildExcludeListRefuses(t *testing.T) {
	bad := []SkipCandidate{
		{Path: "", Kind: SkipFile},
		{Path: "/", Kind: SkipFolder},
		{Path: "a\nb", Kind: SkipFile},
		{Path: "a\rb", Kind: SkipFile},
		{Path: "a\x00b", Kind: SkipFile},
		{Path: "a\tb", Kind: SkipFile},
		{Path: "a b", Kind: SkipFile},
		{Path: "a\u0085b", Kind: SkipFile},
		{Path: "a\\b", Kind: SkipFile},
		{Path: "../x", Kind: SkipFile},
		{Path: "a/./b", Kind: SkipFile},
		{Path: "a//b", Kind: SkipFile},
		{Path: "a/", Kind: SkipFolder},
		{Path: "bad\xffutf8", Kind: SkipFile},
		{Path: "ok", Kind: SkipKind("other")},
	}
	for _, c := range bad {
		out, err := BuildExcludeList([]SkipCandidate{{Path: "fine.txt", Kind: SkipFile}, c})
		if !errors.Is(err, ErrBadExcludePath) || out != nil {
			t.Errorf("%q: out=%q err=%v, want refusal", c.Path, out, err)
		}
	}
	if _, err := BuildExcludeList(nil); !errors.Is(err, ErrBadExcludePath) {
		t.Errorf("empty list: %v", err)
	}
	// a file name ending in a space or a dot (P159): the final space becomes "[ ]", which --exclude-from keeps
	if out, err := BuildExcludeList([]SkipCandidate{{Path: "trailing space.txt ", Kind: SkipFile}, {Path: "trailing dot.", Kind: SkipFile},
		{Path: "a [x] ", Kind: SkipFile}}); err != nil || string(out) != `/a \[x\][ ]`+"\n/trailing dot.\n/trailing space.txt[ ]\n" {
		t.Errorf("file ending in a space or dot: %q %v", out, err)
	}
	// a folder name ending in a space is fine: the rule continues with /**
	if out, err := BuildExcludeList([]SkipCandidate{{Path: "dir /sub ", Kind: SkipFolder}}); err != nil || string(out) != "/dir /sub /**\n" {
		t.Errorf("folder with spaces: %q %v", out, err)
	}
}

// With a real rclone (AAM_TEST_RCLONE=<path to rclone.exe>) the rules are checked against rclone itself on a
// tiny temp tree: the named files are excluded, decoys and the unrelated files are listed.
func TestBuildExcludeListWithRealRclone(t *testing.T) {
	exe := os.Getenv("AAM_TEST_RCLONE")
	if exe == "" {
		t.Skip("AAM_TEST_RCLONE not set")
	}
	root := t.TempDir()
	mk := func(rel string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	excluded := []string{"a[1] {x,y}.txt", "{{d}}/in.txt", "# ; (e)+^$", "m/ഫ [2].txt", "dir/sub/deep.txt"}
	kept := []string{"a1 x.txt", "a1 y.txt", "d/in.txt", "m/ഫ 2.txt", "plain.txt", "dirx/z.txt", "dir/keep.txt"}
	for _, f := range append(append([]string{}, excluded...), kept...) {
		if strings.ContainsAny(f, `*?<>|"`) {
			continue
		}
		mk(f)
	}
	out, err := BuildExcludeList([]SkipCandidate{
		{Path: "a[1] {x,y}.txt", Kind: SkipFile}, {Path: "{{d}}", Kind: SkipFolder}, {Path: "# ; (e)+^$", Kind: SkipFile},
		{Path: "m/ഫ [2].txt", Kind: SkipFile}, {Path: "dir/sub", Kind: SkipFolder},
	})
	if err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(t.TempDir(), "ex.txt")
	if err := os.WriteFile(list, out, 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command(exe, "lsf", "-R", "--files-only", "--exclude-from", list, "--ignore-case", root).Output()
	if err != nil {
		t.Fatalf("rclone lsf: %v", err)
	}
	got := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n")), "\n")
	if !sameSet(got, kept) {
		t.Errorf("listed %q, want %q", got, kept)
	}
}
