package setup_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/winsys"
)

// TestZ1_ReinstallOnKeptDataNoAnswers is the Go side of 2.1 B2: the wizard's third mode (config.toml exists, the
// program was uninstalled with --keep-data) runs `aam.exe install --quiet` with no answers. It must re-create
// the service, the task and the firewall rule, and keep config.toml and the history database unchanged.
func TestZ1_ReinstallOnKeptDataNoAnswers(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	src := filepath.Join(base, "Data")
	if err := os.MkdirAll(src, 0o750); err != nil {
		t.Fatal(err)
	}
	ansPath := filepath.Join(base, "answers.json")
	b, _ := json.Marshal(setup.Answers{
		FirmName: "Test Firm", AdminPassword: testAdminPW, SourceMode: "whole_drive", SourcePath: src,
		CloudBucket: "aam-test", SMTPUsername: "a@example.test", Alerts: []string{"ops@example.test"},
		SMTPPassword: "app-secret-1234",
	})
	if err := os.WriteFile(ansPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	fw := &fakeWin{elevated: true, users: map[string]bool{}, svcState: winsys.StateStopped}
	d := setup.Deps{Win: fw, Paths: p, Secrets: secrets.Open(p.Secrets(), fakeCipher{}), Probes: okProbes}
	ctx := context.Background()

	if res := setup.Install(ctx, d, setup.Options{AnswersPath: ansPath}); res.Exit != 0 {
		t.Fatalf("first install: %+v", res)
	}
	cfgBefore, err := os.ReadFile(p.Config())
	if err != nil {
		t.Fatal(err)
	}
	dbBefore, err := os.Stat(p.DB())
	if err != nil {
		t.Fatalf("history database missing after install: %v", err)
	}

	if res := setup.Uninstall(ctx, d, true, false); res.Exit != 0 {
		t.Fatalf("uninstall --keep-data: %+v", res)
	}
	if fw.svcState != winsys.StateNotInstalled || fw.taskReg {
		t.Fatalf("uninstall left the service or task: %+v", fw)
	}
	fw.fwExists = false

	res := setup.Install(ctx, d, setup.Options{}) // what the wizard runs in mode 3: no answers
	if res.Exit != 0 {
		t.Fatalf("reinstall on kept data: %+v\n%s", res, res.Report)
	}
	if fw.svcState != winsys.StateRunning || !fw.taskReg || !fw.fwExists {
		t.Fatalf("service, task and firewall rule were not re-created: %+v", fw)
	}
	cfgAfter, err := os.ReadFile(p.Config())
	if err != nil || string(cfgAfter) != string(cfgBefore) {
		t.Fatalf("config.toml changed by the reinstall (err %v)", err)
	}
	dbAfter, err := os.Stat(p.DB())
	if err != nil || dbAfter.Size() < dbBefore.Size() {
		t.Fatalf("history database was lost or emptied (err %v)", err)
	}
}
