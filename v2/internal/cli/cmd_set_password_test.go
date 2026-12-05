package cli_test

// ---------------------------------------------------------------------------
// M5-C16 CLI tests: `aam set-password admin|viewer [--clear]`.
// Spec: 22 s6.6 (steps 1-4), 22 s3 (store ModeTool, password.Hash/Verify/CheckNew), 22 s6.1 (dispatch,
// usage exit 2, -h exit 0, elevation exit 3, newer database exit 6 with Event Log 191), 22 s11 (no
// secret on any output, in argv or in a log), 22 s4 (admin_hash and viewer_hash settings), 17 s6.11 and
// 17 s10.9 (the dashboard handler is the parity reference: src v2/internal/web/h_password.go).
// Named TestCLI_SetPassword_* and not CLI-031..033 because CLI-030 is the rotate row (D-164); the spec
// section is cited in each comment instead.
// The database is real SQLite in a temp root. WinOps is faked (elevation, Event Log ids).
// ---------------------------------------------------------------------------

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aam/internal/cli"
	"aam/internal/password"
	"aam/internal/paths"
	"aam/internal/store"
)

const (
	spPWAdmin      = "admin pass phrase 1"
	spPWViewer     = "viewer pass phrase 2"
	spPWHashPrefix = "$argon2id$v=19$m=65536,t=3,p=2$" // 03 s9 Argon2 parameters, via password.Hash
)

// spWin is a WinOps fake. It records the Event Log ids written.
type spWin struct {
	elevated bool
	eventIDs []int
}

func (w *spWin) IsWindowsService() (bool, error)     { return false, nil }
func (w *spWin) IsElevated() bool                    { return w.elevated }
func (w *spWin) CurrentUser() string                 { return `HOST\admin` }
func (w *spWin) ServiceState(string) (string, error) { return "stopped", nil }
func (w *spWin) EventLog(id int, _, _ string) error  { w.eventIDs = append(w.eventIDs, id); return nil }
func (w *spWin) RunService(context.Context) int      { return 0 }

type spResult struct {
	code   int
	stdout string
	stderr string
	win    *spWin
}

// spFixture makes a root with a migrated, empty aam.db: no admin and no viewer password yet.
func spFixture(t *testing.T) paths.Paths {
	t.Helper()
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	if err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: store.ModeCreate, Root: p.Root})
	if err != nil {
		t.Fatalf("store.Open(create): %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close: %v", err)
	}
	return p
}

// spRun runs cli.Run with the given args, stdin text and elevation.
func spRun(t *testing.T, p paths.Paths, stdin string, elevated bool, args ...string) spResult {
	t.Helper()
	var out, errb bytes.Buffer
	win := &spWin{elevated: elevated}
	code := cli.Run(cli.Env{
		Stdin:  strings.NewReader(stdin),
		Stdout: &out,
		Stderr: &errb,
		Paths:  p,
		Win:    win,
	}, args)
	return spResult{code: code, stdout: out.String(), stderr: errb.String(), win: win}
}

// spSet runs `set-password <args>` elevated.
func spSet(t *testing.T, p paths.Paths, stdin string, args ...string) spResult {
	t.Helper()
	return spRun(t, p, stdin, true, append([]string{"set-password"}, args...)...)
}

// spDouble is the stdin of the two hidden prompts: the new password, then the repeat.
func spDouble(pw string) string { return pw + "\n" + pw + "\n" }

// spMustSet sets a role through the verb and stops the test when the setup itself fails.
func spMustSet(t *testing.T, p paths.Paths, role, pw string) {
	t.Helper()
	r := spSet(t, p, spDouble(pw), role)
	if r.code != cli.ExitOK {
		t.Fatalf("setup set-password %s: code=%d, want 0 (stderr=%q)", role, r.code, r.stderr)
	}
}

// spSetting reads one settings value through the store in ModeTool. An absent key gives "".
func spSetting(t *testing.T, p paths.Paths, key string) string {
	t.Helper()
	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: store.ModeTool, Root: p.Root, Now: time.Now})
	if err != nil {
		t.Fatalf("store.Open(tool) reading %s: %v", key, err)
	}
	defer db.Close()
	v, _, err := db.GetSetting(context.Background(), key)
	if err != nil {
		t.Fatalf("GetSetting(%s): %v", key, err)
	}
	return v
}

// spVerifies reports whether pw matches the stored PHC string. An empty string never matches.
func spVerifies(t *testing.T, phc, pw string) bool {
	t.Helper()
	if phc == "" {
		return false
	}
	ok, err := password.Verify(phc, pw)
	if err != nil {
		t.Fatalf("password.Verify on stored hash: %v", err)
	}
	return ok
}

// spFingerprint is the session fingerprint of the two stored hashes (03 s10.9, 17).
func spFingerprint(t *testing.T, p paths.Paths) string {
	t.Helper()
	return password.Fingerprint(spSetting(t, p, store.KeyAdminHash), spSetting(t, p, store.KeyViewerHash))
}

// spWalk calls fn with the path and bytes of every file under root.
func spWalk(t *testing.T, root string, fn func(path string, data []byte)) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		fn(path, data)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
}

// spTreeHas reports whether any file under root contains needle (used for the log line password_set).
func spTreeHas(t *testing.T, root, needle string) bool {
	t.Helper()
	found := false
	spWalk(t, root, func(_ string, data []byte) {
		if bytes.Contains(data, []byte(needle)) {
			found = true
		}
	})
	return found
}

// spAssertNoSecret fails when the plain password appears in any output or in any file under root
// (database, write-ahead log, application logs). 22 s11: no secret is ever printed or logged.
func spAssertNoSecret(t *testing.T, root, pw string, outputs ...string) {
	t.Helper()
	for _, o := range outputs {
		if strings.Contains(o, pw) {
			t.Errorf("output echoes the password: %q", o)
		}
	}
	spWalk(t, root, func(path string, data []byte) {
		if bytes.Contains(data, []byte(pw)) {
			t.Errorf("file %s holds the plain password", path)
		}
	})
}

// spNotUnknown fails when the verb is not dispatched at all. A missing verb also exits 2, so the
// usage tests need this check to fail until the verb exists.
func spNotUnknown(t *testing.T, r spResult) {
	t.Helper()
	if strings.Contains(r.stderr, "does not know the command") {
		t.Errorf("set-password is not a known verb: stderr=%q", r.stderr)
	}
}

// 22 s6.6 step 3 and 4: the first setup of the admin password, the "not set up" recovery path. Two equal
// valid inputs store an Argon2id hash in admin_hash, the viewer hash stays untouched, the output and the
// log are as the spec says, and the password is not echoed.
func TestCLI_SetPassword_AdminFirstSetup(t *testing.T) {
	p := spFixture(t)
	r := spSet(t, p, spDouble(spPWAdmin), "admin")
	if r.code != cli.ExitOK {
		t.Fatalf("set-password admin code=%d, want 0 (stderr=%q)", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "Password saved.") {
		t.Errorf("stdout %q lacks 'Password saved.'", r.stdout)
	}
	combined := r.stdout + r.stderr
	for _, prompt := range []string{"New password:", "Repeat:"} {
		if !strings.Contains(combined, prompt) {
			t.Errorf("prompt %q is not shown (22 s6.6 step 3)", prompt)
		}
	}
	// 22 s6.6 step 4: the running service needs no restart, so the answer must not ask for one.
	if strings.Contains(strings.ToLower(r.stdout), "restart") {
		t.Errorf("stdout %q asks for a restart; sessions end without one (22 s6.6 step 4)", r.stdout)
	}

	admin := spSetting(t, p, store.KeyAdminHash)
	if !strings.HasPrefix(admin, spPWHashPrefix) {
		t.Fatalf("admin_hash %q is not an Argon2id PHC string with the 03 s9 parameters (password.Hash)", admin)
	}
	if !spVerifies(t, admin, spPWAdmin) {
		t.Error("admin_hash does not verify the entered password")
	}
	if spVerifies(t, admin, spPWAdmin+"x") {
		t.Error("admin_hash verifies a different password")
	}
	if v := spSetting(t, p, store.KeyViewerHash); v != "" {
		t.Errorf("viewer_hash = %q after an admin set, want untouched (empty)", v)
	}
	if !spTreeHas(t, p.Root, "password_set") {
		t.Error("no log line password_set under the root (22 s6.6 step 4)")
	}
	spAssertNoSecret(t, p.Root, spPWAdmin, r.stdout, r.stderr)
}

// 22 s6.6 step 3 and 4 for the viewer role: the viewer hash is stored and the admin hash is unchanged.
func TestCLI_SetPassword_ViewerSetAfterAdmin(t *testing.T) {
	p := spFixture(t)
	spMustSet(t, p, "admin", spPWAdmin)
	adminBefore := spSetting(t, p, store.KeyAdminHash)

	r := spSet(t, p, spDouble(spPWViewer), "viewer")
	if r.code != cli.ExitOK {
		t.Fatalf("set-password viewer code=%d, want 0 (stderr=%q)", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "Password saved.") {
		t.Errorf("stdout %q lacks 'Password saved.'", r.stdout)
	}
	viewer := spSetting(t, p, store.KeyViewerHash)
	if !strings.HasPrefix(viewer, spPWHashPrefix) || !spVerifies(t, viewer, spPWViewer) {
		t.Errorf("viewer_hash does not hold an Argon2id hash of the viewer password")
	}
	if got := spSetting(t, p, store.KeyAdminHash); got != adminBefore {
		t.Error("admin_hash changed by a viewer set")
	}
	spAssertNoSecret(t, p.Root, spPWViewer, r.stdout, r.stderr)
}

// 22 s6.6 step 1 and 22 s6.1 step 4: the role is required and must be admin or viewer. An unknown role,
// a missing role, an extra positional argument (a password given in argv) and an unknown flag all exit 2
// and store nothing.
func TestCLI_SetPassword_UsageErrorsExitTwo(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"no role", nil},
		{"unknown role", []string{"owner"}},
		{"password given in argv", []string{"admin", spPWAdmin}},
		{"unknown flag", []string{"admin", "--nope"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := spFixture(t)
			r := spSet(t, p, spDouble(spPWAdmin), tc.args...)
			if r.code != cli.ExitUsage {
				t.Fatalf("code=%d, want %d (stderr=%q)", r.code, cli.ExitUsage, r.stderr)
			}
			spNotUnknown(t, r)
			if v := spSetting(t, p, store.KeyAdminHash); v != "" {
				t.Errorf("admin_hash written by a usage error: %q", v)
			}
			if v := spSetting(t, p, store.KeyViewerHash); v != "" {
				t.Errorf("viewer_hash written by a usage error: %q", v)
			}
		})
	}
}

// 22 s6.6 step 1: --clear is only for the viewer. `admin --clear` exits 2 and the admin hash stays as it
// was. Both flag positions are accepted for the viewer and the admin is refused either way.
func TestCLI_SetPassword_ClearOnlyForViewer(t *testing.T) {
	p := spFixture(t)
	spMustSet(t, p, "admin", spPWAdmin)
	before := spSetting(t, p, store.KeyAdminHash)

	for _, args := range [][]string{{"admin", "--clear"}, {"--clear", "admin"}} {
		r := spSet(t, p, "", args...)
		if r.code != cli.ExitUsage {
			t.Errorf("set-password %v code=%d, want %d (admin cannot be cleared)", args, r.code, cli.ExitUsage)
		}
		spNotUnknown(t, r)
		if strings.Contains(r.stdout, "removed") {
			t.Errorf("set-password %v reports a removal: %q", args, r.stdout)
		}
	}
	if got := spSetting(t, p, store.KeyAdminHash); got != before {
		t.Error("admin_hash changed by a refused admin --clear")
	}
	if !spVerifies(t, spSetting(t, p, store.KeyAdminHash), spPWAdmin) {
		t.Error("admin password no longer verifies after a refused admin --clear")
	}
}

// 22 s6.6 step 2: `viewer --clear` stores an empty viewer_hash, prints "Viewer password removed.", exits 0,
// reads no prompt and changes the session fingerprint. Both flag positions work: the spec form has the
// flag after the role, and the Go flag package stops at the first positional argument.
func TestCLI_SetPassword_ViewerClear(t *testing.T) {
	forms := [][]string{{"viewer", "--clear"}, {"--clear", "viewer"}}
	for _, form := range forms {
		t.Run(strings.Join(form, " "), func(t *testing.T) {
			p := spFixture(t)
			spMustSet(t, p, "admin", spPWAdmin)
			spMustSet(t, p, "viewer", spPWViewer)
			fpBefore := spFingerprint(t, p)

			// The stdin holds a valid pair. A clear must not read it.
			r := spRun(t, p, spDouble(spPWViewer), true, append([]string{"set-password"}, form...)...)
			if r.code != cli.ExitOK {
				t.Fatalf("code=%d, want 0 (stderr=%q)", r.code, r.stderr)
			}
			if !strings.Contains(r.stdout, "Viewer password removed.") {
				t.Errorf("stdout %q lacks 'Viewer password removed.'", r.stdout)
			}
			if combined := r.stdout + r.stderr; strings.Contains(combined, "New password:") || strings.Contains(combined, "Repeat:") {
				t.Errorf("a clear asked for a new password: %q", combined)
			}
			if v := spSetting(t, p, store.KeyViewerHash); v != "" {
				t.Errorf("viewer_hash = %q after clear, want empty", v)
			}
			if !spVerifies(t, spSetting(t, p, store.KeyAdminHash), spPWAdmin) {
				t.Error("admin password changed by a viewer clear")
			}
			if fpAfter := spFingerprint(t, p); fpAfter == fpBefore {
				t.Error("session fingerprint unchanged after clearing the viewer password (17 s10.9)")
			}
		})
	}
}

// 22 s6.6 step 2 on a fresh install: clearing a viewer password that was never set is still exit 0.
func TestCLI_SetPassword_ViewerClearWhenNeverSet(t *testing.T) {
	p := spFixture(t)
	r := spSet(t, p, "", "viewer", "--clear")
	if r.code != cli.ExitOK {
		t.Fatalf("code=%d, want 0 (stderr=%q)", r.code, r.stderr)
	}
	if v := spSetting(t, p, store.KeyViewerHash); v != "" {
		t.Errorf("viewer_hash = %q, want empty", v)
	}
}

// 22 s6.6 step 3 and password.CheckNew: once the viewer is cleared its hash is empty and cannot match,
// so the old viewer password is allowed again for the admin.
func TestCLI_SetPassword_ClearedViewerDoesNotBlockAdmin(t *testing.T) {
	p := spFixture(t)
	spMustSet(t, p, "viewer", spPWAdmin)
	if r := spSet(t, p, "", "viewer", "--clear"); r.code != cli.ExitOK {
		t.Fatalf("viewer --clear code=%d (stderr=%q)", r.code, r.stderr)
	}
	r := spSet(t, p, spDouble(spPWAdmin), "admin")
	if r.code != cli.ExitOK {
		t.Fatalf("admin set with the cleared viewer's old password: code=%d, want 0 (stderr=%q)", r.code, r.stderr)
	}
	if !spVerifies(t, spSetting(t, p, store.KeyAdminHash), spPWAdmin) {
		t.Error("admin_hash does not verify the password")
	}
}

// 22 s6.6 step 3: the two prompts must match. A mismatch exits 1 and the stored hash is not replaced.
func TestCLI_SetPassword_MismatchRefused(t *testing.T) {
	p := spFixture(t)
	spMustSet(t, p, "admin", spPWAdmin)
	before := spSetting(t, p, store.KeyAdminHash)

	r := spSet(t, p, spPWViewer+"\n"+spPWAdmin+"\n", "admin")
	if r.code != cli.ExitFail {
		t.Fatalf("mismatch admin code=%d, want %d (stderr=%q)", r.code, cli.ExitFail, r.stderr)
	}
	if r.stderr == "" {
		t.Error("mismatch gave no message on stderr")
	}
	if got := spSetting(t, p, store.KeyAdminHash); got != before {
		t.Error("admin_hash replaced by a mismatched entry")
	}
	if !spVerifies(t, before, spPWAdmin) {
		t.Fatal("setup hash does not verify the setup password")
	}

	r = spSet(t, p, spPWViewer+"\n"+spPWAdmin+"\n", "viewer")
	if r.code != cli.ExitFail {
		t.Fatalf("mismatch viewer code=%d, want %d (stderr=%q)", r.code, cli.ExitFail, r.stderr)
	}
	if v := spSetting(t, p, store.KeyViewerHash); v != "" {
		t.Errorf("viewer_hash written by a mismatched entry: %q", v)
	}
	spAssertNoSecret(t, p.Root, spPWViewer, r.stdout, r.stderr)
}

// password.CheckNew rules through the verb (22 s6.6 step 3, 17 s6.1): at least 10 runes (not bytes), at most
// 1024 bytes, no control character. A refusal exits 1 and stores nothing.
func TestCLI_SetPassword_CheckNewRules(t *testing.T) {
	long1024 := strings.Repeat("a", 1024)
	cases := []struct {
		name string
		pw   string
		ok   bool
	}{
		{"empty", "", false},
		{"nine ASCII runes", "abcdefghi", false},
		{"ten ASCII runes", "abcdefghij", true},
		{"nine Malayalam runes (more than ten bytes)", strings.Repeat("അ", 9), false},
		{"ten Malayalam runes", strings.Repeat("അ", 10), true},
		{"tab inside", "abcdefgh\tij", false},
		{"control character inside", "abcdefgh\x01ij", false},
		{"1024 bytes", long1024, true},
		{"1025 bytes", long1024 + "a", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := spFixture(t)
			r := spSet(t, p, spDouble(tc.pw), "admin")
			if tc.ok {
				if r.code != cli.ExitOK {
					t.Fatalf("code=%d, want 0 (stderr=%q)", r.code, r.stderr)
				}
				if !spVerifies(t, spSetting(t, p, store.KeyAdminHash), tc.pw) {
					t.Error("admin_hash does not verify the accepted password")
				}
				return
			}
			if r.code != cli.ExitFail {
				t.Fatalf("code=%d, want %d (stderr=%q)", r.code, cli.ExitFail, r.stderr)
			}
			if r.stderr == "" {
				t.Error("refusal gave no message on stderr")
			}
			if v := spSetting(t, p, store.KeyAdminHash); v != "" {
				t.Errorf("admin_hash written for a refused password: %q", v)
			}
		})
	}
}

// 22 s6.6 step 3: the other role's password may not be reused. Both directions are refused with exit 1 and
// nothing is stored for the refused role.
func TestCLI_SetPassword_EqualToOtherRoleRefused(t *testing.T) {
	t.Run("admin equal to viewer", func(t *testing.T) {
		p := spFixture(t)
		spMustSet(t, p, "viewer", spPWViewer)
		r := spSet(t, p, spDouble(spPWViewer), "admin")
		if r.code != cli.ExitFail {
			t.Fatalf("code=%d, want %d (stderr=%q)", r.code, cli.ExitFail, r.stderr)
		}
		if r.stderr == "" {
			t.Error("refusal gave no message on stderr")
		}
		if v := spSetting(t, p, store.KeyAdminHash); v != "" {
			t.Errorf("admin_hash written although it equals the viewer password: %q", v)
		}
		if !spVerifies(t, spSetting(t, p, store.KeyViewerHash), spPWViewer) {
			t.Error("viewer_hash changed by the refused admin set")
		}
	})
	t.Run("viewer equal to admin", func(t *testing.T) {
		p := spFixture(t)
		spMustSet(t, p, "admin", spPWAdmin)
		r := spSet(t, p, spDouble(spPWAdmin), "viewer")
		if r.code != cli.ExitFail {
			t.Fatalf("code=%d, want %d (stderr=%q)", r.code, cli.ExitFail, r.stderr)
		}
		if r.stderr == "" {
			t.Error("refusal gave no message on stderr")
		}
		if v := spSetting(t, p, store.KeyViewerHash); v != "" {
			t.Errorf("viewer_hash written although it equals the admin password: %q", v)
		}
		if !spVerifies(t, spSetting(t, p, store.KeyAdminHash), spPWAdmin) {
			t.Error("admin_hash changed by the refused viewer set")
		}
	})
}

// Same role, same password: allowed (only the other role is compared), and a new salt gives a new hash.
func TestCLI_SetPassword_SameRoleSamePasswordAccepted(t *testing.T) {
	p := spFixture(t)
	spMustSet(t, p, "admin", spPWAdmin)
	before := spSetting(t, p, store.KeyAdminHash)

	r := spSet(t, p, spDouble(spPWAdmin), "admin")
	if r.code != cli.ExitOK {
		t.Fatalf("re-set of the admin password code=%d, want 0 (stderr=%q)", r.code, r.stderr)
	}
	after := spSetting(t, p, store.KeyAdminHash)
	if after == before {
		t.Error("admin_hash unchanged: Hash must draw a new random salt on every set")
	}
	if !spVerifies(t, after, spPWAdmin) {
		t.Error("new admin_hash does not verify the password")
	}
}

// The repeat prompt needs its own line. Only one line of input is a failed repeat: exit 1, nothing stored.
func TestCLI_SetPassword_RepeatMissingRefused(t *testing.T) {
	p := spFixture(t)
	r := spSet(t, p, spPWAdmin+"\n", "admin")
	if r.code != cli.ExitFail {
		t.Fatalf("code=%d, want %d (stderr=%q)", r.code, cli.ExitFail, r.stderr)
	}
	if strings.Contains(r.stdout, "Password saved.") {
		t.Error("success printed although the repeat was missing")
	}
	if v := spSetting(t, p, store.KeyAdminHash); v != "" {
		t.Errorf("admin_hash written without a repeat: %q", v)
	}
}

// 22 s6.6 step 3: spaces are kept, not trimmed (password.CheckNew), and a CRLF line end is not part of the
// password (the console line reader strips only the line end).
func TestCLI_SetPassword_SpacesKeptAndCRLFStripped(t *testing.T) {
	p := spFixture(t)
	pw := "  spaced phrase 3  "
	r := spSet(t, p, pw+"\r\n"+pw+"\r\n", "admin")
	if r.code != cli.ExitOK {
		t.Fatalf("code=%d, want 0 (stderr=%q)", r.code, r.stderr)
	}
	admin := spSetting(t, p, store.KeyAdminHash)
	if !spVerifies(t, admin, pw) {
		t.Error("admin_hash does not verify the password with its leading and trailing spaces and no CR")
	}
	if spVerifies(t, admin, strings.TrimSpace(pw)) {
		t.Error("admin_hash verifies the trimmed password: spaces were not kept")
	}
}

// 22 s6.6 step 3: after a refused admin set (equal to the viewer password) nothing is left behind, and a
// valid admin set on the next run succeeds. Guards against a refusal that leaves the verb in a bad state.
func TestCLI_SetPassword_RefusalThenValidRetry(t *testing.T) {
	p := spFixture(t)
	spMustSet(t, p, "viewer", spPWViewer)
	if r := spSet(t, p, spDouble(spPWViewer), "admin"); r.code != cli.ExitFail {
		t.Fatalf("admin equal to viewer code=%d, want %d", r.code, cli.ExitFail)
	}
	r := spSet(t, p, spDouble(spPWAdmin), "admin")
	if r.code != cli.ExitOK {
		t.Fatalf("valid retry code=%d, want 0 (stderr=%q)", r.code, r.stderr)
	}
	if !spVerifies(t, spSetting(t, p, store.KeyAdminHash), spPWAdmin) {
		t.Error("admin_hash does not verify the valid retry password")
	}
}

// 22 s6.6 step 4 and 17 s10.9: a password change changes the session fingerprint, so old sessions end. The CLI
// needs no service call for it: the fingerprint is a function of the stored hashes only.
func TestCLI_SetPassword_ChangeChangesSessionFingerprint(t *testing.T) {
	p := spFixture(t)
	spMustSet(t, p, "admin", spPWAdmin)
	fp1 := spFingerprint(t, p)
	spMustSet(t, p, "admin", spPWViewer)
	fp2 := spFingerprint(t, p)
	if fp1 == fp2 {
		t.Error("session fingerprint unchanged after an admin password change (17 s10.9)")
	}
}

// 22 s6.1 step 5 and the s6.1 table: this verb needs elevation. Not elevated: exit 3, the stored hashes stay as
// they were, for both the set and the clear.
func TestCLI_SetPassword_NotElevatedWritesNothing(t *testing.T) {
	p := spFixture(t)
	spMustSet(t, p, "viewer", spPWViewer)
	viewerBefore := spSetting(t, p, store.KeyViewerHash)

	r := spRun(t, p, spDouble(spPWAdmin), false, "set-password", "admin")
	if r.code != cli.ExitNotElevated {
		t.Fatalf("admin set not elevated: code=%d, want %d (stderr=%q)", r.code, cli.ExitNotElevated, r.stderr)
	}
	if !strings.Contains(r.stderr, "administrator") {
		t.Errorf("stderr %q does not say administrator rights are needed", r.stderr)
	}
	if v := spSetting(t, p, store.KeyAdminHash); v != "" {
		t.Errorf("admin_hash written without elevation: %q", v)
	}

	r = spRun(t, p, "", false, "set-password", "viewer", "--clear")
	if r.code != cli.ExitNotElevated {
		t.Fatalf("viewer clear not elevated: code=%d, want %d", r.code, cli.ExitNotElevated)
	}
	if got := spSetting(t, p, store.KeyViewerHash); got != viewerBefore {
		t.Error("viewer_hash changed without elevation")
	}
}

// 22 s6.1 step 8: the store refuses a newer database (min_reader_version above this binary). Any verb that
// opens the store exits 6 and writes Event Log 191. Nothing is stored.
func TestCLI_SetPassword_NewerDatabaseExitSix(t *testing.T) {
	p := spFixture(t)
	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: store.ModeTool, Root: p.Root, Now: time.Now})
	if err != nil {
		t.Fatalf("store.Open(tool): %v", err)
	}
	if err := db.SetSetting(context.Background(), store.KeyMinReaderVersion, "999"); err != nil {
		t.Fatalf("SetSetting(min_reader_version): %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close: %v", err)
	}

	r := spSet(t, p, spDouble(spPWAdmin), "admin")
	if r.code != cli.ExitDBNewer {
		t.Fatalf("code=%d, want %d (stderr=%q)", r.code, cli.ExitDBNewer, r.stderr)
	}
	if !strings.Contains(r.stdout+r.stderr, "needs a newer version") {
		t.Errorf("no newer-version message: stdout=%q stderr=%q", r.stdout, r.stderr)
	}
	ids := 0
	for _, id := range r.win.eventIDs {
		if id == 191 {
			ids++
		}
	}
	if ids != 1 {
		t.Errorf("Event Log 191 count = %d, want 1 (ids=%v)", ids, r.win.eventIDs)
	}
	// The tool-mode open refuses a newer database, so the check reads the row in ModeReadOnly, which
	// skips the reader-version gate.
	db, _, err = store.Open(context.Background(), store.OpenOptions{Mode: store.ModeReadOnly, Root: p.Root, Now: time.Now})
	if err != nil {
		t.Fatalf("store.Open(read-only): %v", err)
	}
	v, _, err := db.GetSetting(context.Background(), store.KeyAdminHash)
	_ = db.Close()
	if err != nil {
		t.Fatalf("GetSetting(admin_hash): %v", err)
	}
	if v != "" {
		t.Errorf("admin_hash written on a newer database: %q", v)
	}
}

// 22 s6.1 verb table ("Needs config": no for set-password): a broken config.toml does not stop it.
func TestCLI_SetPassword_DoesNotNeedConfig(t *testing.T) {
	p := spFixture(t)
	if err := os.WriteFile(p.Config(), []byte("this is = not [valid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := spSet(t, p, spDouble(spPWAdmin), "admin")
	if r.code != cli.ExitOK {
		t.Fatalf("code=%d, want 0 with an invalid config.toml (stderr=%q)", r.code, r.stderr)
	}
	if !spVerifies(t, spSetting(t, p, store.KeyAdminHash), spPWAdmin) {
		t.Error("admin_hash does not verify the password")
	}
}

// 22 s3: set-password opens the store in ModeTool, which never creates a database. With no aam.db the verb
// fails with exit 1 and leaves no database behind. The spec gives no exit code for this case; 1 is the store
// error code of 22 s10, so the test pins 1 and the report flags it as an open choice.
func TestCLI_SetPassword_NoDatabaseFailsWithoutCreating(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	if err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	r := spSet(t, p, spDouble(spPWAdmin), "admin")
	if r.code != cli.ExitFail {
		t.Fatalf("code=%d, want %d (stderr=%q)", r.code, cli.ExitFail, r.stderr)
	}
	if _, err := os.Stat(p.DB()); err == nil {
		t.Error("set-password created aam.db; ModeTool must not create it")
	}
}

// -h after the verb prints its usage to Stdout and exits 0 (22 s6.1 step 2).
func TestCLI_SetPassword_HelpExitsZero(t *testing.T) {
	p := spFixture(t)
	r := spRun(t, p, "", true, "set-password", "-h")
	if r.code != cli.ExitOK {
		t.Fatalf("set-password -h code=%d, want 0 (stderr=%q)", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "set-password") {
		t.Errorf("usage on stdout %q does not name the verb", r.stdout)
	}
}
