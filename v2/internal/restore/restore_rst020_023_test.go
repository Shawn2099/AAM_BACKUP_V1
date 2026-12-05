package restore

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"aam/internal/config"
	"aam/internal/testsupport"
)

// rstSessionFor returns a session whose only configured state is the live source folder (checkDest reads nothing else).
func rstSessionFor(src string) *session {
	cfg := config.Default()
	cfg.Source.Path = src
	cfg.NAS = nil
	return &session{cfg: &cfg}
}

// makeJunction creates a directory junction (no privilege needed). It skips the test when the volume refuses it.
func makeJunction(t *testing.T, link, target string) {
	t.Helper()
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Skipf("junction not available here: %v: %s", err, bytes.TrimSpace(out))
	}
}

var procGetShortPathName = syscall.NewLazyDLL("kernel32.dll").NewProc("GetShortPathNameW")

// shortPathName returns the 8.3 alias of p, or p itself when the volume has none.
func shortPathName(t *testing.T, p string) string {
	t.Helper()
	in, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 1024)
	n, _, callErr := procGetShortPathName.Call(uintptr(unsafe.Pointer(in)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n > uintptr(len(buf)) {
		t.Skipf("GetShortPathName failed: %v", callErr)
	}
	return syscall.UTF16ToString(buf[:n])
}

// RST-020: containment of the restore destination against the live source (spec 23 s6.7, R3).
// Refused rows must return the live-data refusal (or any refusal for the \\?\ form, which is not a drive path);
// allowed rows must return no refusal and no error. The junction and 8.3 rows need a real file system.
func TestRST020_ContainmentRefusals(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("drive-letter destinations and 8.3 names are Windows rules")
	}
	base := t.TempDir()
	src := filepath.Join(base, "Data")
	if err := os.MkdirAll(src, 0o750); err != nil {
		t.Fatal(err)
	}
	s := rstSessionFor(src)

	refused := []struct{ name, dest string }{
		{"child", filepath.Join(src, "x")},
		{"same_folder", src},
		{"case_upper", strings.ToUpper(src) + `\x`},
		{"case_lower", strings.ToLower(src) + `\x`},
		{"dot_segment", src + `\.\x`},
		{"dotdot_back_in", src + `\sub\..\x`},
	}
	for _, tc := range refused {
		t.Run("refused_"+tc.name, func(t *testing.T) {
			reason, existed, err := s.checkDest(tc.dest)
			if err != nil {
				t.Fatalf("checkDest(%q) error: %v", tc.dest, err)
			}
			if reason != liveDataMessage {
				t.Errorf("checkDest(%q) reason = %q, want %q (existed=%v)", tc.dest, reason, liveDataMessage, existed)
			}
		})
	}

	t.Run("refused_forward_slashes_by_drive_rule", func(t *testing.T) {
		// Forward slashes fail the drive-letter rule (driveRe wants a backslash) before containment runs.
		dest := strings.ReplaceAll(src, `\`, "/") + "/x"
		reason, _, err := s.checkDest(dest)
		if err != nil {
			t.Fatalf("checkDest error: %v", err)
		}
		if reason != fullPathMessage {
			t.Errorf("checkDest(%q) reason = %q, want %q", dest, reason, fullPathMessage)
		}
	})

	// L8 (CLI flow findings 2026-12-04): only a network path gets the network message; a relative or
	// drive-relative path is asked for in full.
	for _, tc := range []struct{ dest, want string }{
		{`Restore\Jan`, fullPathMessage},
		{`.\out`, fullPathMessage},
		{`D:`, fullPathMessage},
		{`D:Restore`, fullPathMessage},
		{`\\nas\share\Restore`, notDriveMessage},
		{`//nas/share/Restore`, notDriveMessage},
	} {
		t.Run("form_"+tc.dest, func(t *testing.T) {
			reason, _, err := s.checkDest(tc.dest)
			if err != nil {
				t.Fatalf("checkDest error: %v", err)
			}
			if reason != tc.want {
				t.Errorf("checkDest(%q) reason = %q, want %q", tc.dest, reason, tc.want)
			}
		})
	}

	t.Run("refused_extended_length_prefix", func(t *testing.T) {
		// \\?\ is not a drive path, so the drive-letter rule refuses it before containment runs.
		reason, _, err := s.checkDest(`\\?\` + src + `\x`)
		if err != nil {
			t.Fatalf("checkDest error: %v", err)
		}
		if reason == "" {
			t.Errorf(`checkDest(\\?\ form) was accepted; want refused`)
		}
	})

	allowed := []struct{ name, dest string }{
		{"sibling_prefix_name", src + "2" + `\x`},
		{"parent_of_source", filepath.Join(base, "new")},
		{"unrelated_folder", filepath.Join(base, "Restored", "stamp")},
	}
	for _, tc := range allowed {
		t.Run("allowed_"+tc.name, func(t *testing.T) {
			reason, existed, err := s.checkDest(tc.dest)
			if err != nil {
				t.Fatalf("checkDest(%q) error: %v", tc.dest, err)
			}
			if reason != "" {
				t.Errorf("checkDest(%q) refused with %q, want allowed", tc.dest, reason)
			}
			if existed {
				t.Errorf("checkDest(%q) reported an existing folder for a missing path", tc.dest)
			}
		})
	}

	t.Run("refused_junction_into_source", func(t *testing.T) {
		// KNOWN GAP (production defect, not fixed here): normalizePath resolves existing ancestors with
		// filepath.EvalSymlinks, which does not follow a directory junction on Windows. A junction into the
		// live source therefore passes containment and checkDest accepts it. The assertion below is what must
		// hold; remove the Skip once restore.go resolves junctions (for example with GetFinalPathNameByHandle).
		link := filepath.Join(base, "J")
		makeJunction(t, link, src)
		reason, _, err := s.checkDest(filepath.Join(link, "x"))
		if err != nil {
			t.Fatalf("checkDest error: %v", err)
		}
		if reason != liveDataMessage {
			t.Errorf("junction into source: reason = %q, want %q", reason, liveDataMessage)
		}
	})

	t.Run("refused_8dot3_alias_of_source", func(t *testing.T) {
		short := shortPathName(t, src)
		if strings.EqualFold(short, src) {
			t.Skip("8.3 short names are not generated for this volume")
		}
		reason, _, err := s.checkDest(short + `\x`)
		if err != nil {
			t.Fatalf("checkDest error: %v", err)
		}
		if reason != liveDataMessage {
			t.Errorf("8.3 alias %q of source: reason = %q, want %q", short, reason, liveDataMessage)
		}
	})
}

// RST-021: each folder this run creates gets the private ACL before anything is copied into it (spec 23 s6.7).
// The recording fake (fakeWin.aclArgvs, fakeWin.onACL) lets the test see every icacls argv and the number of
// rclone copy calls made so far at each ApplyACL call.
func TestRST021_ACLBeforeCopy(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(t *testing.T, f *fixture) (answers, dest string)
		existed bool
	}{
		{
			name: "default_dest",
			setup: func(_ *testing.T, f *fixture) (string, string) {
				return "1\n\nYES\n", filepath.Join(f.restoreRoot, restoreStamp)
			},
		},
		{
			name: "typed_new_folder",
			setup: func(_ *testing.T, f *fixture) (string, string) {
				dest := filepath.Join(f.base, "fresh")
				return "1\n" + dest + "\nYES\n", dest
			},
		},
		{
			name: "typed_existing_empty_folder",
			setup: func(t *testing.T, f *fixture) (string, string) {
				dest := filepath.Join(f.base, "existing")
				if err := os.MkdirAll(dest, 0o750); err != nil {
					t.Fatal(err)
				}
				return "1\n" + dest + "\nYES\n", dest
			},
			existed: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, restoreConfig("fy", false), cloudFYRules()...)
			answers, dest := tc.setup(t, f)
			f.answer(answers)
			var copiesAtACL []int
			f.win.onACL = func() { copiesAtACL = append(copiesAtACL, len(f.calls("copy"))) }

			if code := f.run(); code != 0 {
				t.Fatalf("exit = %d, want 0; out:\n%s", code, f.out.String())
			}
			if len(copiesAtACL) == 0 {
				t.Fatal("ApplyACL was never called")
			}
			for i, n := range copiesAtACL {
				if n != 0 {
					t.Errorf("ApplyACL call %d ran after %d rclone copy call(s); want 0", i, n)
				}
			}
			if n := len(f.calls("copy")); n != 1 {
				t.Fatalf("copy calls = %d, want 1", n)
			}

			var destArgvs [][]string
			for _, a := range f.win.aclArgvs {
				if len(a) > 0 && a[0] == dest {
					destArgvs = append(destArgvs, a)
				}
			}
			if tc.existed {
				if len(destArgvs) != 0 {
					t.Errorf("existing folder got ACL argvs %v; want none", destArgvs)
				}
				if !strings.Contains(f.out.String(), noPermsNotice) {
					t.Errorf("missing permissions notice for an existing folder; out:\n%s", f.out.String())
				}
				return
			}
			// Grant first (inheritance still on), then inheritance off, then drop the broad groups.
			if len(destArgvs) != 3 {
				t.Fatalf("ACL argvs for %s = %v, want 3 (grant, inheritance off, remove groups)", dest, destArgvs)
			}
			if !containsStr(destArgvs[0], "/grant") || !containsStr(destArgvs[1], "/inheritance:r") || !containsStr(destArgvs[2], "/remove:g") {
				t.Errorf("ACL argvs out of order: %v", destArgvs)
			}
			if fi, err := os.Stat(dest); err != nil || !fi.IsDir() {
				t.Errorf("destination %s not created as a folder: %v", dest, err)
			}
		})
	}
}

// RST-022: Ctrl+C or console close during the copy stops rclone and disconnects the NAS share once, and only
// if this run connected it (spec 23 s6.9). The fake handler is fired from the test while fakerclone hangs.
func TestRST022_CtrlCMidCopy(t *testing.T) {
	cases := []struct {
		name        string
		withNAS     bool
		answers     string
		rules       []testsupport.Rule
		wantCancels int
	}{
		{"cloud_not_connected", false, "1\n\nYES\n", cloudFYRules(), 0},
		{"nas_connected", true, "2\n1\n\nYES\n", nasFYRules(), 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rules := append([]testsupport.Rule{{Cmd: "copy", Hang: true}}, tc.rules...)
			f := newFixture(t, restoreConfig("fy", tc.withNAS), rules...)
			f.answer(tc.answers)

			done := make(chan int, 1)
			go func() { done <- f.run() }()

			// Wait until fakerclone has recorded the copy call (it records before it hangs).
			deadline := time.After(60 * time.Second)
			for !copyRecorded(f.callsPath) {
				select {
				case code := <-done:
					t.Fatalf("Run returned %d before the copy started; out:\n%s", code, f.out.String())
				case <-deadline:
					t.Fatal("copy never started")
				case <-time.After(20 * time.Millisecond):
				}
			}

			// Ctrl+C, then a second console event: the cleanup must still disconnect only once.
			if !f.win.fireConsoleClose() {
				t.Fatal("Run registered no console handler")
			}
			f.win.fireConsoleClose()

			var code int
			select {
			case code = <-done:
			case <-time.After(60 * time.Second):
				t.Fatal("Run did not return after Ctrl+C")
			}
			if code != 1 {
				t.Errorf("exit = %d, want 1; out:\n%s", code, f.out.String())
			}
			if !strings.Contains(f.out.String(), "AAM Backup stopped. The files that AAM Backup copied are in") {
				t.Errorf("missing stopped message; out:\n%s", f.out.String())
			}
			cancels := 0
			for _, c := range f.win.Calls("WNet") {
				if c.Name == "Cancel" {
					cancels++
				}
			}
			if cancels != tc.wantCancels {
				t.Errorf("WNet Cancel calls = %d, want %d", cancels, tc.wantCancels)
			}
		})
	}
}

// copyRecorded reports whether fakerclone has written a copy call to the calls file. It reads raw bytes so that a
// line still being written is never parsed.
func copyRecorded(callsPath string) bool {
	b, err := os.ReadFile(callsPath)
	if err != nil {
		return false
	}
	return bytes.Contains(b, []byte(`"argv":["copy"`))
}

// RST-023: a destination that is a reparse point (symlink or junction) is refused; a plain empty folder is accepted
// as the control (spec 23 s6.7). The real link stands in for a fake lstat result.
func TestRST023_ReparsePointRefused(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("drive-letter destinations are a Windows rule")
	}
	base := t.TempDir()
	src := filepath.Join(base, "Data")
	target := filepath.Join(base, "Target")
	for _, d := range []string{src, target} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	s := rstSessionFor(src)

	t.Run("control_plain_empty_folder_accepted", func(t *testing.T) {
		reason, existed, err := s.checkDest(target)
		if err != nil {
			t.Fatalf("checkDest error: %v", err)
		}
		if reason != "" || !existed {
			t.Errorf("plain empty folder: reason = %q, existed = %v; want accepted and existing", reason, existed)
		}
	})

	t.Run("symlink_refused", func(t *testing.T) {
		link := filepath.Join(base, "SymLink")
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlink creation not permitted here: %v", err)
		}
		reason, _, err := s.checkDest(link)
		if err != nil {
			t.Fatalf("checkDest error: %v", err)
		}
		if reason != "That folder is a link to another place. Choose a different folder." {
			t.Errorf("symlink destination: reason = %q, want refusal", reason)
		}
	})

	t.Run("junction_refused", func(t *testing.T) {
		link := filepath.Join(base, "Junction")
		makeJunction(t, link, target)
		reason, _, err := s.checkDest(link)
		if err != nil {
			t.Fatalf("checkDest error: %v", err)
		}
		if reason != "That folder is a link to another place. Choose a different folder." {
			t.Errorf("junction destination: reason = %q, want refusal", reason)
		}
	})
}
