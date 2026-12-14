package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/paths"
)

// #58 --bin-dir: the setup program runs the new aam.exe from its staging folder, so the program folder comes
// from --bin-dir. upgradeEnv sets Paths.Bin and the quick doctor's paths, and refuses anything else.
func TestS1_UpgradeEnvBinDir(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, "stage")
	bin := filepath.Join(root, "Program Files", "AAM Backup")
	empty := filepath.Join(root, "empty")
	for _, d := range []string{stage, bin, empty} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(stage, "aam.exe"), filepath.Join(bin, "aam.exe")} {
		if err := os.WriteFile(f, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	data := filepath.Join(root, "data")
	base := Env{Paths: paths.New(data, stage), Doctor: newLiveDoctorOps(paths.New(data, stage), nil)}

	cases := []struct {
		name    string
		upgrade bool
		binDir  string
		newBin  string
		wantErr string
		wantBin string
	}{
		{"no flag: unchanged", true, "", stage, "", stage},
		{"installed folder", true, bin, stage, "", bin},
		{"without --upgrade", false, bin, "", "only for --upgrade", ""},
		{"relative path", true, `AAM Backup`, stage, "absolute", ""},
		{"no installed aam.exe", true, empty, stage, "does not hold the installed aam.exe", ""},
		{"same as --new-bin", true, stage, stage, "It cannot be the --new-bin folder", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, err := upgradeEnv(base, tc.upgrade, tc.binDir, tc.newBin)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if env.Paths.Bin != tc.wantBin || env.Paths.Root != data {
				t.Errorf("paths = %+v, want Bin %s Root %s", env.Paths, tc.wantBin, data)
			}
			if d := env.Doctor.(liveDoctorOps); d.paths.Bin != tc.wantBin {
				t.Errorf("doctor Bin = %s, want %s (the quick doctor must check the installed folder)", d.paths.Bin, tc.wantBin)
			}
		})
	}
}

// #58 through cmdInstall: a bad --bin-dir is a usage error before anything is changed.
func TestS1_InstallBinDirWithoutUpgradeIsUsage(t *testing.T) {
	var out, errb bytes.Buffer
	env := Env{Stdout: &out, Stderr: &errb, Paths: paths.New(t.TempDir(), t.TempDir())}
	if rc := cmdInstall(env, []string{"--bin-dir", t.TempDir()}); rc != ExitUsage {
		t.Fatalf("exit %d, want %d; stderr %q", rc, ExitUsage, errb.String())
	}
	if !strings.Contains(errb.String(), "only for --upgrade") {
		t.Errorf("stderr = %q", errb.String())
	}
}

// #58 --bin-dir in a lab build: production folders are refused, a lab folder passes.
func TestS1_LabBinDirCheck(t *testing.T) {
	pf := `C:\Program Files`
	t.Setenv("ProgramData", `C:\ProgramData`)
	cases := []struct {
		dir string
		ok  bool
	}{
		{`C:\aam_lab\upg7\bin`, true},
		{`C:\Program Files\AAM Backup`, false},
		{`c:\program files\aam backup\`, false},
		{`C:\ProgramData\AAM`, false},
		{`C:\AAMBackup\bin`, false},
		{`C:\Program Files\AAM Backup Lab`, true},
	}
	for _, tc := range cases {
		if err := labBinDirCheck(tc.dir, pf); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok=%v", tc.dir, err, tc.ok)
		}
	}
}
