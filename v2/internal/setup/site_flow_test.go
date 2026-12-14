package setup_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/config"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/setup"
	"aam/internal/winsys"
)

// TestSiteFlowKitFilesNotNeededAfterInstall (P304 site rehearsal, docs/ui/SITE_REHEARSAL_2026-12-14.md): the
// answers JSON the wizard writes after the values-file pre-fill (BuildAnswersJson in v2/installer/aam.iss), with
// the values the NAS file printed in its /preview run and the key file in the kit folder, installs; then the kit
// files are deleted (CLEAN UP.cmd) and the product still has everything: config.toml has the cloud storage, the
// folder, the NAS path, user, MAC, broadcast and shutdown, and secrets.dpapi has the key and both passwords.
// Nothing in config.toml points into the kit folder.
func TestSiteFlowKitFilesNotNeededAfterInstall(t *testing.T) {
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	src := filepath.Join(base, "Data")
	if err := os.MkdirAll(src, 0o750); err != nil {
		t.Fatal(err)
	}
	kit := filepath.Join(base, "AAM Support Kit (copy 2)")
	if err := os.MkdirAll(kit, 0o750); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(kit, "sole-copy-aam-key.json")
	if err := os.WriteFile(keyPath, []byte(validGCSKey), 0o600); err != nil {
		t.Fatal(err)
	}
	// The keys and value forms of BuildAnswersJson; the values as the wizard boxes hold them after the pre-fill.
	wiz := map[string]any{
		"firm_name": "Sole Copy & Co", "source_mode": "fy", "source_path": src,
		"cloud_bucket": "sole-copy-abc123", "cloud_prefix": "main", "gcs_key_file": keyPath,
		"smtp_host": "smtp.gmail.com", "smtp_port": 587, "smtp_username": "aam.sender@gmail.com",
		"smtp_password": "abcdabcdabcdabcd", "alerts": []string{"owner@example.in"}, "reports": []string{},
		"admin_name": "Admin", "admin_password": testAdminPW,
		"nas_path": `\\NAS-PC\aam_backup`, "nas_username": `NAS-PC\aambackup`, "nas_password": "Nas-Pass-2026",
		"nas_wake_mac": "6C:4B:90:25:70:5F", "nas_wake_broadcast": "10.255.255.255", "nas_shutdown_after_backup": true,
	}
	b, err := json.Marshal(wiz)
	if err != nil {
		t.Fatal(err)
	}
	ansPath := filepath.Join(base, "answers.json")
	if err := os.WriteFile(ansPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	fw := &fakeWin{elevated: true, users: map[string]bool{}, svcState: winsys.StateStopped}
	sec := secrets.Open(p.Secrets(), fakeCipher{})
	res := setup.Install(context.Background(), setup.Deps{Win: fw, Paths: p, Secrets: sec, Probes: okProbes}, setup.Options{AnswersPath: ansPath})
	if res.Exit != 0 {
		t.Fatalf("install: %+v", res)
	}

	// CLEAN UP.cmd deletes the kit files.
	if err := os.RemoveAll(kit); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(p.Config())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Cloud.Bucket != "sole-copy-abc123" || cfg.Cloud.Prefix != "main" {
		t.Errorf("cloud = %q / %q", cfg.Cloud.Bucket, cfg.Cloud.Prefix)
	}
	n := cfg.NAS
	if n == nil || n.Path != `\\NAS-PC\aam_backup` || n.Username != `NAS-PC\aambackup` || !n.WOL.Enabled ||
		!strings.EqualFold(n.WOL.MAC, "6C:4B:90:25:70:5F") || n.WOL.Broadcast != "10.255.255.255" || !n.ShutdownAfterBackup {
		t.Errorf("nas = %+v", n)
	}
	raw, _ := os.ReadFile(p.Config())
	for _, bad := range []string{"AAM Support Kit", "aam-key.json", "gcs_key", "PRIVATE KEY", "Nas-Pass-2026", "abcdabcdabcdabcd"} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("config.toml holds %q", bad)
		}
	}
	for name, want := range map[string]string{
		secrets.NameGCSKeyJSON:   validGCSKey,
		secrets.NameSMTPPassword: "abcdabcdabcdabcd",
		secrets.NameNASPassword:  "Nas-Pass-2026",
	} {
		if v, err := sec.Get(name); err != nil || v != want {
			t.Errorf("secret %s = %q, %v", name, v, err)
		}
	}
}
