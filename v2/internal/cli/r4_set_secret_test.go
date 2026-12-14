package cli_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"aam/internal/cli"
	"aam/internal/paths"
	"aam/internal/winsys"
)

// TestR4_9_SetSecretSMTPRefreshesLastGood: `aam set-secret smtp_password` rewrites last_good_alerts.json so the
// watchdog's fallback mail holds the new password (R4-9).
func TestR4_9_SetSecretSMTPRefreshesLastGood(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	_ = p.EnsureDirs()
	src := filepath.Join(base, "src")
	if err := os.MkdirAll(src, 0o750); err != nil {
		t.Fatal(err)
	}
	toml := `schema_version = 1
firm_name = "Test Firm"
[source]
mode = "whole_drive"
path = ` + strconv.Quote(src) + `
[cloud]
bucket = "test-bucket"
schedule = "daily 22:00"
[notifications]
smtp_host = "smtp.gmail.com"
smtp_port = 587
smtp_username = "a@example.test"
sender = "a@example.test"
alerts = ["ops@example.test"]
`
	if err := os.WriteFile(p.Config(), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	env := cli.Env{Stdin: strings.NewReader("abcdefghijklmnop\n"), Stdout: &out, Stderr: &errBuf, Paths: p, Win: fakeWin{elevated: true}}
	if code := cli.Run(env, []string{"set-secret", "smtp_password"}); code != cli.ExitOK {
		t.Fatalf("code=%d stderr=%s", code, errBuf.String())
	}
	raw, err := os.ReadFile(p.LastGoodAlerts())
	if err != nil {
		t.Fatalf("last_good_alerts.json not written: %v (stderr %s)", err, errBuf.String())
	}
	var lg struct {
		Enc string `json:"smtp_password_dpapi"`
	}
	if err := json.Unmarshal(raw, &lg); err != nil {
		t.Fatal(err)
	}
	blob, err := base64.StdEncoding.DecodeString(lg.Enc)
	if err != nil || len(blob) == 0 {
		t.Fatalf("smtp_password_dpapi empty (%v)", err)
	}
	plain, err := winsys.Unprotect(blob)
	if err != nil || string(plain) != "abcdefghijklmnop" {
		t.Fatalf("last good password mismatch (err %v)", err)
	}
}
