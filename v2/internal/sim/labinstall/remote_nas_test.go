//go:build sim

package labinstall

import (
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/config"
	"aam/internal/setup"
	"aam/internal/sim/scenario"
)

// remoteInputs are the L00d inputs: the real NAS lane folder from the scenario (lab.nas = "remote").
func remoteInputs(t *testing.T) Inputs {
	t.Helper()
	in := inputs(t)
	sc, err := scenario.Load(filepath.Join("..", "scenarios", "L00d_demo_cut_remote.toml"))
	if err != nil {
		t.Fatal(err)
	}
	in.Scenario = sc
	if err := in.Plan.UseRemoteNAS(sc.Lab.NASPath, sc.Lab.NASUser); err != nil {
		t.Fatal(err)
	}
	in.NASPassword = "Aa1xreal"
	return in
}

// TestRemoteNASAnswers: a remote lane installs the product with nas.path = <lane folder>\main on the real
// share, the share login as user, wake and shutdown off; the password goes by set-secret only.
func TestRemoteNASAnswers(t *testing.T) {
	in := remoteInputs(t)
	b, err := Answers(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), in.NASPassword) {
		t.Fatal("the NAS password is in the answers file")
	}
	var a setup.Answers
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		t.Fatal(err)
	}
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg := a.ToConfig()
	env := config.Env{
		PathExists: func(string) (bool, error) { return true, nil },
		LocalNames: func() []string { return []string{"localhost"} },
		LocalIPs:   func() []net.IP { return nil },
	}
	for _, p := range config.Validate(&cfg, env) {
		if p.Severity == config.SevError {
			t.Errorf("config error: %s: %s", p.Key, p.Msg)
		}
	}
	if cfg.NAS == nil || cfg.NAS.Path != `\\DESKTOP-N7II2M6\aam_nas\aam_sim_L00d\main` || cfg.NAS.Username != `DESKTOP-N7II2M6\aambackup` ||
		cfg.NAS.WOL.Enabled || cfg.NAS.ShutdownAfterBackup {
		t.Fatalf("nas %+v", cfg.NAS)
	}

	var calls []call
	if err := Install(recorder(&calls, nil), in, true, Hooks{}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range calls {
		if c.cmd.Step == "set-secret nas_password" {
			found = c.fileBody == in.NASPassword
		}
		if strings.Contains(c.cmd.String(), in.NASPassword) {
			t.Fatalf("password on a command line: %s", c.cmd)
		}
	}
	if !found {
		t.Fatal("nas_password not set from the given password")
	}
}
