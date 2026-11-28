package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/cli"
	"aam/internal/paths"
)

func TestCLI_M1Verbs(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	_ = p.EnsureDirs()

	// set-secret via Stdin
	var out, errBuf bytes.Buffer
	code := cli.Run(cli.Env{
		Stdin:  strings.NewReader("my-smtp-app-pass\n"),
		Stdout: &out,
		Stderr: &errBuf,
		Paths:  p,
		Win:    fakeWin{elevated: true},
	}, []string{"set-secret", "smtp_password"})
	if code != cli.ExitOK {
		t.Fatalf("set-secret code=%d stderr=%s", code, errBuf.String())
	}
	if _, err := os.Stat(p.Secrets()); err != nil {
		t.Fatalf("expected secrets.dpapi created: %v", err)
	}

	// mail-test without config -> ExitConfig (5)
	out.Reset()
	errBuf.Reset()
	code = cli.Run(cli.Env{
		Stdout: &out,
		Stderr: &errBuf,
		Paths:  p,
		Win:    fakeWin{elevated: true},
	}, []string{"mail-test"})
	if code != cli.ExitConfig {
		t.Fatalf("mail-test missing config code=%d, want %d (stderr=%s)", code, cli.ExitConfig, errBuf.String())
	}

	// watchdog -> always ExitOK (0)
	out.Reset()
	errBuf.Reset()
	code = cli.Run(cli.Env{
		Stdout: &out,
		Stderr: &errBuf,
		Paths:  p,
		Win:    fakeWin{elevated: true},
	}, []string{"watchdog"})
	if code != cli.ExitOK {
		t.Fatalf("watchdog code=%d, want 0", code)
	}

	// install not elevated -> ExitNotElevated (3)
	code = cli.Run(cli.Env{
		Stdout: &out,
		Stderr: &errBuf,
		Paths:  p,
		Win:    fakeWin{elevated: false},
	}, []string{"install"})
	if code != cli.ExitNotElevated {
		t.Fatalf("install not elevated code=%d, want 3", code)
	}
}
