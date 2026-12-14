package cli_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/cli"
	"aam/internal/paths"
)

type fakeWin struct {
	elevated bool
}

func (f fakeWin) IsWindowsService() (bool, error) { return false, nil }
func (f fakeWin) IsElevated() bool                { return f.elevated }
func (f fakeWin) CurrentUser() string             { return `HOST\admin` }
func (f fakeWin) ServiceState(string) (string, error) {
	return "stopped", nil
}
func (f fakeWin) EventLog(int, string, string) error { return nil }
func (f fakeWin) RunService(context.Context) int     { return 0 }

func TestCLI001_002_005_006_009_010_036(t *testing.T) {
	p := paths.New(t.TempDir(), t.TempDir())
	now := func() time.Time { return time.Date(2026, time.November, 28, 18, 0, 0, 0, buildinfo.IST()) }

	// CLI-001: no verb -> ExitUsage (2)
	var out, errBuf bytes.Buffer
	code := cli.Run(cli.Env{Stdout: &out, Stderr: &errBuf, Paths: p, Now: now, Win: fakeWin{elevated: true}}, nil)
	if code != cli.ExitUsage {
		t.Errorf("no verb code = %d, want %d", code, cli.ExitUsage)
	}

	// CLI-002: unknown verb -> ExitUsage (2)
	out.Reset()
	errBuf.Reset()
	code = cli.Run(cli.Env{Stdout: &out, Stderr: &errBuf, Paths: p, Now: now, Win: fakeWin{elevated: true}}, []string{"bogus"})
	if code != cli.ExitUsage {
		t.Errorf("unknown verb code = %d, want %d", code, cli.ExitUsage)
	}

	// CLI-005 / CLI-036: version needs no elevation, prints buildinfo.String()
	out.Reset()
	errBuf.Reset()
	code = cli.Run(cli.Env{Stdout: &out, Stderr: &errBuf, Paths: p, Now: now, Win: fakeWin{elevated: false}}, []string{"version"})
	if code != cli.ExitOK || !strings.Contains(out.String(), "aam ") {
		t.Errorf("version = (code=%d, out=%q)", code, out.String())
	}

	// CLI-006: non-version verb without elevation -> ExitNotElevated (3)
	out.Reset()
	errBuf.Reset()
	code = cli.Run(cli.Env{Stdout: &out, Stderr: &errBuf, Paths: p, Now: now, Win: fakeWin{elevated: false}}, []string{"status"})
	if code != cli.ExitNotElevated {
		t.Errorf("un-elevated status code = %d, want %d", code, cli.ExitNotElevated)
	}

	// CLI-009 / CLI-010: missing config -> ExitConfig (5)
	out.Reset()
	errBuf.Reset()
	code = cli.Run(cli.Env{Stdout: &out, Stderr: &errBuf, Paths: p, Now: now, Win: fakeWin{elevated: true}}, []string{"run", "backup", "--target", "cloud"})
	if code != cli.ExitConfig {
		t.Errorf("missing config run code = %d, want %d (stderr=%q)", code, cli.ExitConfig, errBuf.String())
	}
}
