package cli_test

// ---------------------------------------------------------------------------
// M5-C14 CLI test: CLI-030 rotate session key (22 s6.5 step 5, spec 22 s12 CLI-030).
// M5.md lists CLI-030 in both C14 and C16 (C16 names it set-password); the spec row is the rotate
// verb, so the test follows the spec. The verb is `set-secret --rotate-session-key`.
// Real DPAPI through winsys.DPAPI{}, as cli_m1_test.go does for set-secret.
// ---------------------------------------------------------------------------

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/cli"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/winsys"
)

// CLI-030: `set-secret --rotate-session-key` changes the 32-byte session key, exits 0 and prints the
// spec message. The SMTP password stored before is unchanged.
func TestCLI030_RotateSessionKey(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	if err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	env := cli.Env{
		Stdin:  strings.NewReader("my-smtp-app-pass\n"),
		Stdout: &out,
		Stderr: &errBuf,
		Paths:  p,
		Win:    fakeWin{elevated: true},
	}
	if code := cli.Run(env, []string{"set-secret", "smtp_password"}); code != cli.ExitOK {
		t.Fatalf("set-secret smtp_password code=%d stderr=%s", code, errBuf.String())
	}

	st := secrets.Open(p.Secrets(), winsys.DPAPI{})
	before, err := st.SessionKey()
	if err != nil {
		t.Fatalf("SessionKey before: %v", err)
	}

	out.Reset()
	errBuf.Reset()
	code := cli.Run(cli.Env{
		Stdout: &out,
		Stderr: &errBuf,
		Paths:  p,
		Win:    fakeWin{elevated: true},
	}, []string{"set-secret", "--rotate-session-key"})
	if code != cli.ExitOK {
		t.Fatalf("set-secret --rotate-session-key code=%d, want 0 (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "New session key saved") {
		t.Errorf("stdout %q lacks the spec message 'New session key saved'", out.String())
	}

	after, err := st.SessionKey()
	if err != nil {
		t.Fatalf("SessionKey after: %v", err)
	}
	if len(after) != 32 || bytes.Equal(before, after) {
		t.Fatalf("session key after rotate: changed=%v len=%d, want changed and 32 bytes",
			!bytes.Equal(before, after), len(after))
	}
	if got, err := st.Get(secrets.NameSMTPPassword); err != nil || got != "my-smtp-app-pass" {
		t.Errorf("smtp_password after rotate = (%q, %v), want the stored value unchanged", got, err)
	}
}
