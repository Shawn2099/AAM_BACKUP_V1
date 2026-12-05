package cli_test

// ---------------------------------------------------------------------------
// M5-C16 CLI tests: `aam set-password admin [--name]`. P281 removed the viewer role from this verb: it now exits 2
// and changes nothing. The old User login (settings viewer_hash) is seeded through the store where a test needs it.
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
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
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

// spSeedViewer writes the old User login (settings viewer_hash) as the dashboard stores it; "" clears it.
func spSeedViewer(t *testing.T, p paths.Paths, pw string) {
	t.Helper()
	h := ""
	if pw != "" {
		var err error
		if h, err = password.Hash(pw, rand.Reader); err != nil {
			t.Fatal(err)
		}
	}
	db := spOpen(t, p)
	defer db.Close()
	if err := db.SetSetting(context.Background(), store.KeyViewerHash, h); err != nil {
		t.Fatal(err)
	}
}

func spOpen(t *testing.T, p paths.Paths) *store.DB {
	t.Helper()
	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: store.ModeTool, Root: p.Root})
	if err != nil {
		t.Fatalf("store.Open(tool): %v", err)
	}
	return db
}

// spUsers returns every users row.
func spUsers(t *testing.T, p paths.Paths) []store.User {
	t.Helper()
	db := spOpen(t, p)
	defer db.Close()
	users, err := db.ListUsers(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	return users
}

// spNoUserPassword is the whole answer of the removed viewer role (P281).
const spNoUserPassword = "There is no User password. The Admin makes and resets users on the Users page."

// spWantViewerRefused asserts the P281 answer: exit 2, that message only, no prompt, nothing written.
func spWantViewerRefused(t *testing.T, p paths.Paths, args ...string) {
	t.Helper()
	viewer, admin, users := spSetting(t, p, store.KeyViewerHash), spSetting(t, p, store.KeyAdminHash), len(spUsers(t, p))
	// The stdin holds a valid pair. The refusal must not read it.
	r := spSet(t, p, spDouble(spPWViewer), args...)
	if r.code != cli.ExitUsage {
		t.Fatalf("set-password %v code=%d, want %d (stderr=%q)", args, r.code, cli.ExitUsage, r.stderr)
	}
	if strings.TrimSpace(r.stderr) != spNoUserPassword || r.stdout != "" {
		t.Errorf("set-password %v: stdout=%q stderr=%q, want only %q", args, r.stdout, r.stderr, spNoUserPassword)
	}
	if spSetting(t, p, store.KeyViewerHash) != viewer || spSetting(t, p, store.KeyAdminHash) != admin || len(spUsers(t, p)) != users {
		t.Errorf("set-password %v changed a login or a user", args)
	}
	spAssertNoSecret(t, p.Root, spPWViewer, r.stdout, r.stderr)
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

// P281: there is no User password on the command line. `set-password viewer` exits 2 and changes nothing, with the
// Admin set up or not.
func TestCLI_SetPassword_ViewerRefused(t *testing.T) {
	p := spFixture(t)
	spWantViewerRefused(t, p, "viewer")
	spMustSet(t, p, "admin", spPWAdmin)
	spWantViewerRefused(t, p, "viewer")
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

// P281: `viewer --clear` is refused like `viewer`, in both flag positions: the stored login stays and the session
// fingerprint does not change.
func TestCLI_SetPassword_ViewerClearRefused(t *testing.T) {
	forms := [][]string{{"viewer", "--clear"}, {"--clear", "viewer"}}
	for _, form := range forms {
		t.Run(strings.Join(form, " "), func(t *testing.T) {
			p := spFixture(t)
			spMustSet(t, p, "admin", spPWAdmin)
			spSeedViewer(t, p, spPWViewer)
			fpBefore := spFingerprint(t, p)
			spWantViewerRefused(t, p, form...)
			if !spVerifies(t, spSetting(t, p, store.KeyViewerHash), spPWViewer) {
				t.Error("the stored User login changed")
			}
			if spFingerprint(t, p) != fpBefore {
				t.Error("session fingerprint changed by a refused clear")
			}
		})
	}
}

// P281 on a fresh install: the refusal does not depend on a stored User password.
func TestCLI_SetPassword_ViewerClearWhenNeverSet(t *testing.T) {
	p := spFixture(t)
	spWantViewerRefused(t, p, "viewer", "--clear")
}

// 22 s6.6 step 3 and password.CheckNew: a cleared User login is empty and cannot match, so the old User password
// is allowed again for the Admin.
func TestCLI_SetPassword_ClearedViewerDoesNotBlockAdmin(t *testing.T) {
	p := spFixture(t)
	spSeedViewer(t, p, spPWAdmin)
	spSeedViewer(t, p, "")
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
	if r.code != cli.ExitUsage {
		t.Fatalf("viewer code=%d, want %d (stderr=%q)", r.code, cli.ExitUsage, r.stderr)
	}
	if v := spSetting(t, p, store.KeyViewerHash); v != "" {
		t.Errorf("viewer_hash written by a refused role: %q", v)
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
		spSeedViewer(t, p, spPWViewer)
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
		if r.code != cli.ExitUsage {
			t.Fatalf("code=%d, want %d (stderr=%q)", r.code, cli.ExitUsage, r.stderr)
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
	spSeedViewer(t, p, spPWViewer)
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
	spSeedViewer(t, p, spPWViewer)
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

// P281: the verb makes the Admin row, mirrors admin_hash, records who did it, and prints the name, never the
// password. --name names a new Admin and renames the stored one; without it the name stays.
func TestCLI_SetPassword_AdminRowNameAndAudit(t *testing.T) {
	p := spFixture(t)
	for i, step := range []struct {
		args []string
		pw   string
		name string
	}{
		{[]string{"admin"}, spPWAdmin, "Admin"},
		{[]string{"--name", "Anil Kumar", "admin"}, spPWViewer, "Anil Kumar"},
		{[]string{"admin"}, spPWAdmin, "Anil Kumar"},
		{[]string{"admin", "--name=Meera"}, spPWViewer, "Meera"},
	} {
		r := spSet(t, p, spDouble(step.pw), step.args...)
		if r.code != cli.ExitOK {
			t.Fatalf("step %d: code=%d (stderr=%q)", i, r.code, r.stderr)
		}
		if !strings.Contains(r.stdout, "The name of the Admin is "+step.name+".") {
			t.Errorf("step %d: stdout %q does not name %q", i, r.stdout, step.name)
		}
		users := spUsers(t, p)
		if len(users) != 1 || users[0].Role != store.RoleAdmin || users[0].Name != step.name {
			t.Fatalf("step %d: users %+v", i, users)
		}
		if users[0].Hash != spSetting(t, p, store.KeyAdminHash) || !spVerifies(t, users[0].Hash, step.pw) {
			t.Errorf("step %d: the Admin row and admin_hash differ or do not verify", i)
		}
		spAssertNoSecret(t, p.Root, step.pw, r.stdout, r.stderr)
	}
	if u := spUsers(t, p); u[0].Epoch != 4 {
		t.Errorf("epoch = %d after one create and three new passwords, want 4", u[0].Epoch)
	}
	db := spOpen(t, p)
	defer db.Close()
	events, err := db.ListAudit(context.Background(), store.AuditFilter{})
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, e := range events {
		count[e.Action]++
		if e.ActorKind != store.ActorCLI || e.ActorName != `HOST\admin` || strings.Contains(e.Detail, "argon2") {
			t.Errorf("event %+v", e)
		}
	}
	if count[store.ActionUserCreate] != 1 || count[store.ActionUserPassword] != 3 || count[store.ActionUserRename] != 2 {
		t.Errorf("audit actions %v", count)
	}
}

// The password must not be the Admin's name, in any case; a bad --name is a usage error; a User's name is taken.
// Nothing is stored in any of them.
func TestCLI_SetPassword_NameRules(t *testing.T) {
	p := spFixture(t)
	for _, tc := range []struct {
		args []string
		pw   string
		code int
	}{
		{[]string{"admin", "--name", "Anil Kumar Nair"}, "anil KUMAR nair", cli.ExitFail},
		{[]string{"admin", "--name", "a@b"}, spPWAdmin, cli.ExitUsage},
		{[]string{"admin", "--name"}, spPWAdmin, cli.ExitUsage},
		{[]string{"admin", "--name="}, spPWAdmin, cli.ExitUsage},
	} {
		r := spSet(t, p, spDouble(tc.pw), tc.args...)
		if r.code != tc.code || r.stderr == "" {
			t.Errorf("%v: code=%d, want %d (stderr=%q)", tc.args, r.code, tc.code, r.stderr)
		}
		if len(spUsers(t, p)) != 0 || spSetting(t, p, store.KeyAdminHash) != "" {
			t.Errorf("%v stored something", tc.args)
		}
	}
	db := spOpen(t, p)
	_, err := db.CreateUser(context.Background(), store.NewUser{Name: "Meera", Role: store.RoleUser, Hash: "x"},
		store.Actor{Kind: store.ActorSystem})
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	r := spSet(t, p, spDouble(spPWAdmin), "admin", "--name", "meera")
	if r.code != cli.ExitFail || !strings.Contains(r.stderr, "a user has this name") || spSetting(t, p, store.KeyAdminHash) != "" {
		t.Errorf("a User's name for the Admin: code=%d stderr=%q", r.code, r.stderr)
	}
}

// P281: `aam users` lists name, role and last login, shows no hash and changes nothing.
func TestCLI_Users(t *testing.T) {
	p := spFixture(t)
	r := spRun(t, p, "", true, "users")
	if r.code != cli.ExitOK || !strings.Contains(r.stdout, "There are no users.") {
		t.Fatalf("no users: code=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	spMustSet(t, p, "admin", spPWAdmin)
	db := spOpen(t, p)
	u, err := db.CreateUser(context.Background(), store.NewUser{Name: "Meera", Role: store.RoleUser, Hash: "secret-hash-value"},
		store.Actor{Kind: store.ActorSystem})
	if err == nil {
		err = db.TouchLastLogin(context.Background(), u.ID, time.Date(2026, 12, 5, 3, 40, 0, 0, time.UTC))
	}
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	before := spUsers(t, p)
	r = spRun(t, p, "", true, "users")
	if r.code != cli.ExitOK {
		t.Fatalf("code=%d (stderr=%q)", r.code, r.stderr)
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(r.stdout), "\n") {
		lines = append(lines, strings.Join(strings.Fields(l), " "))
	}
	want := []string{"Name Role Last Login", "Admin Admin Never", "Meera User 5 Dec 2026 09:10"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("output %q, want %q", lines, want)
	}
	if strings.Contains(r.stdout, "argon2") || strings.Contains(r.stdout, "secret-hash-value") {
		t.Errorf("a hash is shown: %q", r.stdout)
	}
	if after := spUsers(t, p); len(after) != len(before) || after[0].Epoch != before[0].Epoch {
		t.Errorf("aam users changed the table")
	}
	if r := spRun(t, p, "", true, "users", "extra"); r.code != cli.ExitUsage {
		t.Errorf("extra argument: code=%d", r.code)
	}
	if r := spRun(t, p, "", false, "users"); r.code != cli.ExitNotElevated {
		t.Errorf("not elevated: code=%d", r.code)
	}
}

// A database that the service did not upgrade yet: both verbs say what to do.
func TestCLI_Users_NotMigrated(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	if err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile("../store/migrations/001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	db, _, err := store.OpenWithMigrations(context.Background(), store.OpenOptions{Mode: store.ModeCreate, Root: p.Root},
		fstest.MapFS{"001_init.sql": {Data: first}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"users"}, {"set-password", "admin"}} {
		r := spRun(t, p, spDouble(spPWAdmin), true, args...)
		if r.code != cli.ExitFail || !strings.Contains(r.stderr, "Start the AAM Backup service once, then run this command again.") {
			t.Errorf("%v: code=%d stderr=%q", args, r.code, r.stderr)
		}
	}
}
