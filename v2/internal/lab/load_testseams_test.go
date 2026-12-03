//go:build testseams

package lab

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// writeCA writes a self-signed CA certificate in PEM to path.
func writeCA(t *testing.T, path string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "lab test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
}

// labKeys returns a valid key set as internal/sim/labfile.Plan.Settings would write it, under base (which
// must contain an aam_sim folder).
func labKeys(t *testing.T, base string) map[string]string {
	t.Helper()
	ca := filepath.Join(base, "pki", "lab_ca.pem")
	if err := os.MkdirAll(filepath.Dir(ca), 0o755); err != nil {
		t.Fatal(err)
	}
	writeCA(t, ca)
	return map[string]string{
		"lane": `"L00_demo"`, "service_name": `"AamLab_L00"`, "task_name": `"AamLabWatchdog_L00"`,
		"home": q(filepath.Join(base, "home")), "dashboard_port": "18400",
		"clock_offset_file": q(filepath.Join(base, "clock_offset.txt")),
		"nettime_url":       `"https://127.0.0.1:18500/"`, "nettime_ca": q(ca), "nas_local_ok": "true",
		"shutdown_exe": q(filepath.Join(base, "bin", "aamsim-nasoff.exe")), "wake_addr": `"127.0.0.1:18700"`,
		"cloud_root": q(filepath.Join(base, "cloud")), "mail_ca": q(ca),
	}
}

func q(s string) string { return strconv.Quote(s) }

func writeLab(t *testing.T, path string, keys map[string]string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("# AAM Backup lab settings (test)\n")
	for _, k := range Keys {
		if v, ok := keys[k]; ok {
			fmt.Fprintf(&b, "%s = %s\n", k, v)
		}
	}
	for k, v := range keys {
		if !contains(Keys, k) {
			fmt.Fprintf(&b, "%s = %s\n", k, v)
		}
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func TestLAB010_LoadValid(t *testing.T) {
	for _, seg := range []string{"aam_sim", "aam_lab"} { // the harness uses aam_sim, the contract says aam_lab: both
		base := filepath.Join(t.TempDir(), seg, "L00")
		keys := labKeys(t, base)
		path := filepath.Join(base, "lab.toml")
		writeLab(t, path, keys)
		s, err := Load(path)
		if err != nil {
			t.Fatalf("%s: Load: %v", seg, err)
		}
		if s.ServiceName != "AamLab_L00" || s.DashboardPort != 18400 || !s.NASLocalOK || s.WakeAddr != "127.0.0.1:18700" {
			t.Errorf("%s: settings %+v", seg, s)
		}
		if s.NettimeRoots() == nil || s.MailRoots() == nil {
			t.Errorf("%s: CA pools not loaded", seg)
		}
		if s.EnvLine != EnvVar+"="+path || len(s.TaskArgs) != 2 || s.TaskArgs[0] != ArgFlag || s.TaskArgs[1] != path {
			t.Errorf("%s: EnvLine %q TaskArgs %q", seg, s.EnvLine, s.TaskArgs)
		}
	}
}

func TestLAB011_LoadRefuses(t *testing.T) {
	base := filepath.Join(t.TempDir(), "aam_sim", "L00")
	good := labKeys(t, base)
	cases := map[string]func(m map[string]string){
		"missing key":                func(m map[string]string) { delete(m, "wake_addr") },
		"unknown key":                func(m map[string]string) { m["cloud_key"] = `"x"` },
		"nas_local_ok without stand": func(m map[string]string) { m["shutdown_exe"] = `""` },
		"real shutdown.exe":          func(m map[string]string) { m["shutdown_exe"] = q(`C:\Windows\System32\shutdown.exe`) },
		"production service name":    func(m map[string]string) { m["service_name"] = `"AamBackup"` },
		"task name not lab":          func(m map[string]string) { m["task_name"] = `"\\AAM\\Watchdog"` },
		"home production":            func(m map[string]string) { m["home"] = q(`C:\AAMBackup`) },
		"home outside lab folders":   func(m map[string]string) { m["home"] = q(filepath.Join(os.TempDir(), "x", "home")) },
		"production port":            func(m map[string]string) { m["dashboard_port"] = "8443" },
		"port not a number":          func(m map[string]string) { m["dashboard_port"] = `"x"` },
		"wake not loopback":          func(m map[string]string) { m["wake_addr"] = `"192.168.1.255:9"` },
		"wake without port":          func(m map[string]string) { m["wake_addr"] = `"127.0.0.1"` },
		"nettime without ca":         func(m map[string]string) { m["nettime_ca"] = `""` },
		"nettime not loopback":       func(m map[string]string) { m["nettime_url"] = `"https://storage.googleapis.com"` },
		"nettime ca unreadable":      func(m map[string]string) { m["nettime_ca"] = q(filepath.Join(base, "none.pem")) },
		"mail ca not pem":            func(m map[string]string) { m["mail_ca"] = q(filepath.Join(base, "lab.toml")) },
		"relative offset file":       func(m map[string]string) { m["clock_offset_file"] = `"clock.txt"` },
		"cloud root outside lab":     func(m map[string]string) { m["cloud_root"] = q(filepath.Join(os.TempDir(), "bucket")) },
		"empty lane":                 func(m map[string]string) { m["lane"] = `""` },
	}
	for name, mutate := range cases {
		m := map[string]string{}
		for k, v := range good {
			m[k] = v
		}
		mutate(m)
		path := filepath.Join(base, "lab.toml")
		writeLab(t, path, m)
		if s, err := Load(path); err == nil {
			t.Errorf("%s: Load accepted: %+v", name, s)
		}
	}
	if _, err := Load(filepath.Join(base, "missing.toml")); err == nil {
		t.Error("missing file accepted")
	}
	if _, err := Load("relative.toml"); err == nil {
		t.Error("relative path accepted")
	}
}

func TestLAB012_EmptyOptionalKeys(t *testing.T) {
	base := filepath.Join(t.TempDir(), "aam_sim", "L01")
	m := labKeys(t, base)
	for _, k := range []string{"nettime_url", "nettime_ca", "cloud_root", "mail_ca", "wake_addr"} {
		m[k] = `""`
	}
	m["nas_local_ok"] = "false"
	m["shutdown_exe"] = `""`
	path := filepath.Join(base, "lab.toml")
	writeLab(t, path, m)
	s, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.NettimeRoots() != nil || s.MailRoots() != nil || s.CloudRoot != "" {
		t.Errorf("empty optional keys gave %+v", s)
	}
}

func TestLAB013_StripArgs(t *testing.T) {
	t.Setenv(EnvVar, "")
	got := StripArgs([]string{"aam.exe", ArgFlag, `C:\aam_sim\L00\lab.toml`, "watchdog"})
	if strings.Join(got, "|") != "aam.exe|watchdog" {
		t.Errorf("StripArgs = %q", got)
	}
	if os.Getenv(EnvVar) != `C:\aam_sim\L00\lab.toml` {
		t.Errorf("%s = %q after StripArgs", EnvVar, os.Getenv(EnvVar))
	}
	if got := StripArgs([]string{"aam.exe", "status"}); strings.Join(got, "|") != "aam.exe|status" {
		t.Errorf("StripArgs without the flag = %q", got)
	}
}
