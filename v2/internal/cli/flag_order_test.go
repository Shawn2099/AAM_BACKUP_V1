package cli_test

// Every verb accepts flags before and after its positional arguments (the Go flag package alone stops at the first
// positional). The secret used here is the harness's fake key, never a real one, and nothing is printed.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/cli"
	"aam/internal/paths"
)

// fakeKeyJSON is a service-account-shaped file with a marker text instead of key material.
func fakeKeyJSON() []byte {
	return []byte(`{"type":"service_account","project_id":"lab","client_email":"flagorder@lab.invalid","private_key":"-----BEGIN PRIVATE KEY-----\nNOT-A-KEY\n-----END PRIVATE KEY-----\n"}`)
}

func flagOrderPaths(t *testing.T) (paths.Paths, string) {
	t.Helper()
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	if err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	return p, base
}

func TestFlagOrder_SetSecret(t *testing.T) {
	for _, order := range []string{"name first", "flag first"} {
		t.Run(order, func(t *testing.T) {
			p, base := flagOrderPaths(t)
			keyFile := filepath.Join(base, "key.json")
			if err := os.WriteFile(keyFile, fakeKeyJSON(), 0o600); err != nil {
				t.Fatal(err)
			}
			args := []string{"set-secret", "gcs_key_json", "--file", keyFile}
			if order == "flag first" {
				args = []string{"set-secret", "--file", keyFile, "gcs_key_json"}
			}
			var out, errb bytes.Buffer
			code := cli.Run(cli.Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Paths: p, Win: fakeWin{elevated: true}}, args)
			if code != cli.ExitOK {
				t.Fatalf("code=%d stderr=%q", code, errb.String())
			}
			if !strings.Contains(out.String(), "Secret gcs_key_json updated.") {
				t.Errorf("stdout %q", out.String())
			}
		})
	}
}

func TestFlagOrder_SetSecretStillRefuses(t *testing.T) {
	p, _ := flagOrderPaths(t)
	for _, args := range [][]string{
		{"set-secret"},
		{"set-secret", "a", "b"},
		{"set-secret", "--rotate-session-key", "gcs_key_json"},
		{"set-secret", "gcs_key_json", "--bogus"},
	} {
		var out, errb bytes.Buffer
		code := cli.Run(cli.Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Paths: p, Win: fakeWin{elevated: true}}, args)
		if code != cli.ExitUsage {
			t.Errorf("%v: code=%d, want %d", args, code, cli.ExitUsage)
		}
	}
}

func TestFlagOrder_Decide(t *testing.T) {
	forms := [][]string{
		{"decide", "adopt_target", "--target", "nas"},
		{"decide", "--target", "nas", "adopt_target"},
	}
	for _, form := range forms {
		t.Run(strings.Join(form, " "), func(t *testing.T) {
			h := newDecideHarness(t, strings.NewReader("ADOPT\n"))
			code := runCLI(t, h.env, form...)
			if code != cli.ExitOK {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, h.out.String(), h.errb.String())
			}
			if len(h.fake.applied) != 1 {
				t.Fatalf("ApplyDecision calls=%d, want 1", len(h.fake.applied))
			}
			if r := h.fake.applied[0]; r.Kind != "adopt_target" || r.Target != "nas" {
				t.Errorf("request %+v", r)
			}
		})
	}
}

func TestFlagOrder_DecideStillRefuses(t *testing.T) {
	for _, args := range [][]string{
		{"decide", "--target", "nas"},
		{"decide", "adopt_target"},
		{"decide", "adopt_target", "extra", "--target", "nas"},
	} {
		h := newDecideHarness(t, strings.NewReader("ADOPT\n"))
		if code := runCLI(t, h.env, args...); code != cli.ExitUsage {
			t.Errorf("%v: exit=%d, want %d", args, code, cli.ExitUsage)
		}
	}
}

// Verbs that take no positional still refuse a stray one, in either order.
func TestFlagOrder_StrayPositionalRefused(t *testing.T) {
	p, _ := flagOrderPaths(t)
	for _, args := range [][]string{
		{"doctor", "stray", "--json"},
		{"doctor", "--json", "stray"},
		{"support-bundle", "stray", "--no-filenames"},
		{"run", "backup", "--target", "nas", "extra"},
	} {
		var out, errb bytes.Buffer
		code := cli.Run(cli.Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Paths: p, Win: fakeWin{elevated: true}}, args)
		if code != cli.ExitUsage {
			t.Errorf("%v: code=%d, want %d (stderr=%q)", args, code, cli.ExitUsage, errb.String())
		}
	}
}
