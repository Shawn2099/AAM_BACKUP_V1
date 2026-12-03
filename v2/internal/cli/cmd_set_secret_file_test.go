package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/cli"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/winsys"
)

// A leading UTF-8 BOM (PowerShell 5.1 Set-Content/Out-File -Encoding utf8) and the trailing line end must
// not become part of a secret read with --file.
func TestSetSecretFileStripsBOMAndLineEnd(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	_ = p.EnsureDirs()
	f := filepath.Join(base, "pw.txt")
	if err := os.WriteFile(f, []byte("\xef\xbb\xbfhunter2-nas-pass\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	env := cli.Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errBuf, Paths: p, Win: fakeWin{elevated: true}}
	if code := cli.Run(env, []string{"set-secret", "nas_password", "--file", f}); code != cli.ExitOK {
		t.Fatalf("code=%d stderr=%s", code, errBuf.String())
	}
	got, err := secrets.Open(p.Secrets(), winsys.DPAPI{}).Get("nas_password")
	if err != nil {
		t.Fatal(err)
	}
	if got != "hunter2-nas-pass" {
		t.Fatalf("stored %q, want %q", got, "hunter2-nas-pass")
	}
}
