package restore

// D-239 tests (M6 restore fix M3): the NAS containment check of the restore destination. containedIn is the
// element-wise comparison; insideNASShare resolves the destination through the file system (mapped drive letters,
// junctions) and fails closed when it does not resolve; checkDest refuses a destination inside the NAS share.
// Real paths are used (no seam): a local folder stands in for the share root, and `subst` stands in for a mapped drive.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"aam/internal/config"
)

// TestD239_ContainedInTable: element-wise, case-insensitive containment of normalised paths.
func TestD239_ContainedInTable(t *testing.T) {
	cases := []struct {
		name string
		c, p string
		want bool
	}{
		{"same_unc_share", `\\nas\share`, `\\nas\share`, true},
		{"child_unc", `\\nas\share\x`, `\\nas\share`, true},
		{"child_unc_upper", `\\NAS\SHARE\X`, `\\nas\share`, true},
		{"child_unc_lower_root_upper", `\\nas\share\x`, `\\NAS\SHARE`, true},
		{"trailing_slash_child", `\\nas\share\`, `\\nas\share`, true},
		{"trailing_slash_root", `\\nas\share\x`, `\\nas\share\`, true},
		{"forward_slashes", `//nas/share/x`, `\\nas\share`, true},
		{"sibling_prefix_share2", `\\nas\share2\x`, `\\nas\share`, false},
		{"sibling_prefix_share2_same_level", `\\nas\share2`, `\\nas\share`, false},
		{"sibling_prefix_datatwo", `C:\Data2\x`, `C:\Data`, false},
		{"parent_of_share", `\\nas`, `\\nas\share`, false},
		{"other_server", `\\nas2\share\x`, `\\nas\share`, false},
		{"drive_not_unc", `C:\nas\share\x`, `\\nas\share`, false},
		{"empty_root_never_contains", `C:\x`, ``, false},
		{"local_child", `C:\Data\sub\x`, `c:\data`, true},
		{"local_parent", `C:\Data`, `C:\Data\sub`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containedIn(tc.c, tc.p); got != tc.want {
				t.Errorf("containedIn(%q, %q) = %v, want %v", tc.c, tc.p, got, tc.want)
			}
		})
	}
}

// d239Session returns a session whose only configured state is the source folder and the NAS path (nas may be "" for no NAS).
func d239Session(src, nas string) *session {
	cfg := config.Default()
	cfg.Source.Path = src
	cfg.NAS = nil
	if nas != "" {
		cfg.NAS = &config.NAS{Path: nas}
	}
	return &session{cfg: &cfg}
}

// d239Windows skips the test off Windows: destinations must be drive paths and the file-system rules are Windows rules.
func d239Windows(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("drive-letter destinations and mapped drives are Windows rules")
	}
}

// TestD239_InsideNASShareLocalRoot: with a real folder standing in for the NAS share, a destination under it (or the
// share itself) is inside; a sibling folder is not.
func TestD239_InsideNASShareLocalRoot(t *testing.T) {
	d239Windows(t)
	base := t.TempDir()
	nas := filepath.Join(base, "nas")
	if err := os.MkdirAll(nas, 0o750); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		dest string
		want bool
	}{
		{"child_of_share", filepath.Join(nas, "x"), true},
		{"deep_child", filepath.Join(nas, "a", "b", "x"), true},
		{"share_itself", nas, true},
		{"upper_case_child", strings.ToUpper(nas) + `\x`, true},
		{"sibling_prefix", filepath.Join(base, "nas2", "x"), false},
		{"parent_of_share", base, false},
		{"unrelated", filepath.Join(base, "Restored", "stamp"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := insideNASShare(tc.dest, nas)
			if err != nil {
				t.Fatalf("insideNASShare(%q) error: %v", tc.dest, err)
			}
			if got != tc.want {
				t.Errorf("insideNASShare(%q) = %v, want %v", tc.dest, got, tc.want)
			}
		})
	}
}

// TestD239_CheckDestRefusesInsideNASShare: checkDest refuses a destination inside the NAS share with the live-data
// message (the NAS is on, so the share root resolves), and allows a folder outside it.
func TestD239_CheckDestRefusesInsideNASShare(t *testing.T) {
	d239Windows(t)
	base := t.TempDir()
	nas := filepath.Join(base, "nas")
	if err := os.MkdirAll(nas, 0o750); err != nil {
		t.Fatal(err)
	}
	s := d239Session(filepath.Join(base, "Data"), nas)

	reason, _, err := s.checkDest(filepath.Join(nas, "restored"))
	if err != nil {
		t.Fatalf("checkDest error: %v", err)
	}
	if reason != liveDataMessage {
		t.Errorf("destination inside NAS share: reason = %q, want %q", reason, liveDataMessage)
	}

	reason, _, err = s.checkDest(filepath.Join(base, "restored"))
	if err != nil {
		t.Fatalf("checkDest error: %v", err)
	}
	if reason != "" {
		t.Errorf("destination outside NAS share refused with %q", reason)
	}
}

// TestD239_CheckDestRefusesJunctionIntoNASShare: a junction whose target is the NAS share is resolved and refused.
func TestD239_CheckDestRefusesJunctionIntoNASShare(t *testing.T) {
	d239Windows(t)
	base := t.TempDir()
	nas := filepath.Join(base, "nas")
	if err := os.MkdirAll(nas, 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "J")
	makeJunction(t, link, nas)
	s := d239Session(filepath.Join(base, "Data"), nas)

	reason, _, err := s.checkDest(filepath.Join(link, "x"))
	if err != nil {
		t.Fatalf("checkDest error: %v", err)
	}
	if reason != liveDataMessage {
		t.Errorf("junction into NAS share: reason = %q, want %q", reason, liveDataMessage)
	}
}

// d239FreeDriveLetter returns a drive letter with nothing mapped to it, or "" when none is free.
func d239FreeDriveLetter() string {
	for c := 'Z'; c >= 'D'; c-- {
		root := string(c) + `:\`
		if _, err := os.Stat(root); err != nil {
			return string(c) + ":"
		}
	}
	return ""
}

// TestD239_MappedDriveToNASShareRefused: a drive letter mapped (subst) to the folder that is the NAS share is resolved
// to that folder, so a destination through the letter is refused. Skipped when no drive letter is free or subst
// is refused; the mapping is removed at cleanup.
func TestD239_MappedDriveToNASShareRefused(t *testing.T) {
	d239Windows(t)
	letter := d239FreeDriveLetter()
	if letter == "" {
		t.Skip("no free drive letter for subst")
	}
	base := t.TempDir()
	nas := filepath.Join(base, "nas")
	if err := os.MkdirAll(nas, 0o750); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("subst", letter, base).CombinedOutput(); err != nil {
		t.Skipf("subst not available: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("subst", letter, "/D").Run() })

	s := d239Session(filepath.Join(base, "Data"), nas)

	// Through the letter the share is at <letter>\nas, which is the same folder as nas.
	reason, _, err := s.checkDest(letter + `\nas\restored`)
	if err != nil {
		t.Fatalf("checkDest error: %v", err)
	}
	if reason != liveDataMessage {
		t.Errorf("mapped drive into NAS share: reason = %q, want %q", reason, liveDataMessage)
	}

	// A folder reached through the letter but outside the share is allowed.
	if err := os.MkdirAll(filepath.Join(base, "other"), 0o750); err != nil {
		t.Fatal(err)
	}
	reason, _, err = s.checkDest(letter + `\other\restored`)
	if err != nil {
		t.Fatalf("checkDest error: %v", err)
	}
	if reason != "" {
		t.Errorf("mapped drive outside NAS share refused with %q", reason)
	}
}

// TestD239_UnresolvableDestinationRefused: a destination on a drive letter with nothing mapped does not resolve, so
// insideNASShare returns an error and checkDest refuses it (fail closed), with NAS on.
func TestD239_UnresolvableDestinationRefused(t *testing.T) {
	d239Windows(t)
	letter := d239FreeDriveLetter()
	if letter == "" {
		t.Skip("no free drive letter to use as an unmapped drive")
	}
	base := t.TempDir()
	nas := filepath.Join(base, "nas")
	if err := os.MkdirAll(nas, 0o750); err != nil {
		t.Fatal(err)
	}
	dest := letter + `\restore\x`

	if _, err := insideNASShare(dest, nas); err == nil {
		t.Errorf("insideNASShare(%q) returned no error for an unresolvable destination; want error (fail closed)", dest)
	}

	s := d239Session(filepath.Join(base, "Data"), nas)
	reason, _, err := s.checkDest(dest)
	if err != nil {
		t.Fatalf("checkDest error: %v", err)
	}
	if reason == "" {
		t.Errorf("checkDest(%q) accepted an unresolvable destination; want refused", dest)
	}
}

// TestD239_CloudRestoreNASOffNotRefused: with NAS not configured (cloud restore) a local destination is not refused
// by the NAS check, and with a configured but unreachable NAS path (NAS off) the destination is compared as written
// and a folder on this computer is allowed.
func TestD239_CloudRestoreNASOffNotRefused(t *testing.T) {
	d239Windows(t)
	base := t.TempDir()
	dest := filepath.Join(base, "restored", "stamp")

	s := d239Session(filepath.Join(base, "Data"), "")
	if reason, _, err := s.checkDest(dest); err != nil || reason != "" {
		t.Errorf("cloud restore (no NAS): checkDest reason=%q err=%v, want allowed", reason, err)
	}

	const unreachable = `\\nas-test.invalid\b\Data`
	s = d239Session(filepath.Join(base, "Data"), unreachable)
	in, err := insideNASShare(dest, unreachable)
	if err != nil {
		t.Fatalf("insideNASShare with NAS off: error %v, want the as-written comparison", err)
	}
	if in {
		t.Errorf("insideNASShare with NAS off reported a local folder inside the unreachable share")
	}
	if reason, _, err := s.checkDest(dest); err != nil || reason != "" {
		t.Errorf("NAS off: checkDest reason=%q err=%v, want allowed", reason, err)
	}
}
