package source

import (
	"os"
	"path/filepath"
	"testing"
)

func TestJoinRel(t *testing.T) {
	cases := [][3]string{
		{`E:\`, "FY26-27", `E:\FY26-27`},
		{`\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy3\`, "FY26-27/a b.txt", `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy3\FY26-27\a b.txt`},
		{`\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy3\data`, "FY26-27", `\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy3\data\FY26-27`},
		{`C:\src`, "", `C:\src`},
		{`C:\src`, "/x", `C:\src\x`},
	}
	for _, c := range cases {
		if got := JoinRel(c[0], c[1]); got != c[2] {
			t.Errorf("JoinRel(%q,%q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestProbeReadable(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "d", "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "empty.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		rel    string
		folder bool
		want   bool
	}{
		{"d/f.txt", false, true},
		{"empty.txt", false, true},
		{"d", true, true},
		{"gone.txt", false, true}, // missing at the source: not a source-read error
		{"gone", true, true},
	} {
		if got, d := ProbeReadable(root, c.rel, c.folder); got != c.want {
			t.Errorf("ProbeReadable(%s) = %v (%s)", c.rel, got, d)
		}
	}
	// A folder probed as a file (or the reverse) that exists but cannot be read that way is unreadable.
	if got, _ := ProbeReadable(root, "d/f.txt", true); got {
		t.Error("a file listed as a folder must not count as readable")
	}
}
