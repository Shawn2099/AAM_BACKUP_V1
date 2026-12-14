package config_test

// UI-H1 (UI flow findings 2026-12-04): a source.path that exists but is a file. Validate warns (P251: the service
// still starts when the source is not usable); the dashboard save refuses it (web TestUIH1_...).

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"aam/internal/config"
)

// TestUIH1_SourcePathIsFileWarning: a file is a path_not_folder warning, never an error; a folder gives no warning,
// and a nil IsDir or an IsDir error skips the check.
func TestUIH1_SourcePathIsFileWarning(t *testing.T) {
	p := writeTempConfig(t, []byte(minWholeDriveTOML))
	exists := func(string) (bool, error) { return true, nil }
	cases := []struct {
		name string
		env  config.Env
		want string // "" = no source.path warning
	}{
		{"file", config.Env{PathExists: exists, IsDir: func(string) (bool, error) { return false, nil }}, "path_not_folder"},
		{"folder", config.Env{PathExists: exists, IsDir: func(string) (bool, error) { return true, nil }}, ""},
		{"no IsDir", config.Env{PathExists: exists}, ""},
		{"IsDir error", config.Env{PathExists: exists, IsDir: func(string) (bool, error) { return false, errors.New("x") }}, ""},
	}
	for _, tc := range cases {
		_, warns, err := config.LoadAndValidate(p, tc.env)
		if err != nil {
			t.Fatalf("%s: LoadAndValidate error %v, want warnings only", tc.name, err)
		}
		var codes []string
		for _, w := range warns {
			if w.Key == "source.path" {
				codes = append(codes, w.Code)
			}
		}
		if (tc.want == "" && len(codes) != 0) || (tc.want != "" && (len(codes) != 1 || codes[0] != tc.want)) {
			t.Errorf("%s: source.path warnings %v, want %q", tc.name, codes, tc.want)
		}
	}
}

// TestUIH1_DefaultEnvIsDir checks the OS-backed IsDir on a real file and folder, and that Validate with the real
// Env warns about a file path.
func TestUIH1_DefaultEnvIsDir(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := config.DefaultEnv()
	if ok, err := env.IsDir(dir); err != nil || !ok {
		t.Errorf("IsDir(folder) = %v, %v; want true", ok, err)
	}
	if ok, err := env.IsDir(file); err != nil || ok {
		t.Errorf("IsDir(file) = %v, %v; want false", ok, err)
	}
	c, err := config.Load(writeTempConfig(t, []byte(minWholeDriveTOML)))
	if err != nil {
		t.Fatal(err)
	}
	c.Source.Path = file
	found := false
	for _, p := range config.Validate(c, env) {
		if p.Key == "source.path" && p.Severity == config.SevError {
			t.Errorf("file path is an error at load: %+v (want a warning, P251)", p)
		}
		if p.Key == "source.path" && p.Code == "path_not_folder" && p.Severity == config.SevWarning {
			found = true
		}
	}
	if !found {
		t.Errorf("Validate with DefaultEnv on a file path: no path_not_folder warning")
	}
}
