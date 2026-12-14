//go:build testseams

package app

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/cloud"
	"aam/internal/config"
	"aam/internal/lab"
	"aam/internal/nas"
	"aam/internal/winsys"
)

// useLab writes a lab file as internal/sim/labfile.Plan.Settings would (a NAS on this machine with the
// shutdown stand-in, the bucket stand-in, the local time server) and makes it this process's lab.
func useLab(t *testing.T) *lab.Settings {
	t.Helper()
	base := filepath.Join(t.TempDir(), "aam_sim", "L00")
	ca := filepath.Join(base, "pki", "lab_ca.pem")
	if err := os.MkdirAll(filepath.Dir(ca), 0o755); err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "lab CA"}, IsCA: true,
		BasicConstraintsValid: true, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
	q := strconv.Quote
	lines := []string{
		`lane = "L00_demo"`, `service_name = "AamLab_L00"`, `task_name = "AamLabWatchdog_L00"`,
		"home = " + q(filepath.Join(base, "home")), "dashboard_port = 18400",
		"clock_offset_file = " + q(filepath.Join(base, "clock_offset.txt")),
		`nettime_url = "https://127.0.0.1:18500/"`, "nettime_ca = " + q(ca), "nas_local_ok = true",
		"shutdown_exe = " + q(filepath.Join(base, "bin", "aamsim-nasoff.exe")), `wake_addr = "127.0.0.1:18700"`,
		"cloud_root = " + q(filepath.Join(base, "cloud")), "mail_ca = " + q(ca),
	}
	path := filepath.Join(base, "lab.toml")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "clock_offset.txt"), []byte("2592000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, restore, err := lab.UseForTest(path)
	if err != nil {
		t.Fatalf("lab file: %v", err)
	}
	t.Cleanup(restore)
	return s
}

// TestLabWiring_NamesPathsConfigTargets: LabInit gives every Windows object its lab name, ResolvePaths uses
// the lab home, the dashboard moves to the lab port, the cloud target is the bucket stand-in, the clock
// checker asks only the lab time server, mail trusts the lab CA, and the program clock carries the offset.
func TestLabWiring_NamesPathsConfigTargets(t *testing.T) {
	saved := []string{winsys.ServiceName, winsys.TaskName, winsys.EventSource, winsys.FirewallRule, winsys.LegacyServiceAccount}
	t.Cleanup(func() {
		winsys.ServiceName, winsys.TaskName, winsys.EventSource, winsys.FirewallRule, winsys.LegacyServiceAccount =
			saved[0], saved[1], saved[2], saved[3], saved[4]
		winsys.SetLabShutdown("")
	})
	s := useLab(t)

	got, err := LabInit()
	if err != nil || got != s {
		t.Fatalf("LabInit() = %v, %v", got, err)
	}
	for name, v := range map[string]string{"ServiceName": winsys.ServiceName, "TaskName": winsys.TaskName, "EventSource": winsys.EventSource, "FirewallRule": winsys.FirewallRule} {
		if strings.Contains(v, "AamBackup") || strings.Contains(v, `\AAM\`) || v == "AAM Backup Dashboard" {
			t.Errorf("winsys.%s = %q after LabInit: a production name", name, v)
		}
	}
	if winsys.ServiceName != "AamLab_L00" || winsys.TaskName != "AamLabWatchdog_L00" || winsys.LegacyServiceAccount != "" {
		t.Errorf("names: service %q task %q legacy %q", winsys.ServiceName, winsys.TaskName, winsys.LegacyServiceAccount)
	}

	p, err := ResolvePaths()
	if err != nil || p.Root != filepath.Clean(s.Home) {
		t.Fatalf("ResolvePaths() = %+v, %v; want Root %s", p, err, s.Home)
	}

	cfg := &config.Config{}
	cfg.Dashboard.Listen = "0.0.0.0:8443"
	cfg.Source.Path = `E:\aam_sim\L00\source`
	lc, err := LabConfig(cfg)
	if err != nil || lc.Dashboard.Listen != "0.0.0.0:18400" || cfg.Dashboard.Listen != "0.0.0.0:8443" {
		t.Fatalf("LabConfig: listen %q (orig %q), %v", lc.Dashboard.Listen, cfg.Dashboard.Listen, err)
	}
	cfg.Source.Path = `C:\AAMBackup\data`
	if _, err := LabConfig(cfg); err == nil {
		t.Fatal("LabConfig accepted a source under C:\\AAMBackup")
	}

	ct, err := CloudTarget(cloud.Options{Bucket: "real-bucket"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ct.(*cloud.Local); !ok || ct.Root() != "aam_gcs:"+filepath.Clean(s.CloudRoot) || ct.Kind() != "gcs" {
		t.Fatalf("CloudTarget = %T root %q kind %q; want the bucket stand-in", ct, ct.Root(), ct.Kind())
	}

	clk := ClockChecker(s.Now, "")
	if clk.URL != s.NettimeURL || clk.URLFallback != "" {
		t.Fatalf("ClockChecker: URL %q fallback %q", clk.URL, clk.URLFallback)
	}
	if MailSend() == nil {
		t.Fatal("MailSend() = nil with mail_ca set")
	}
	if d := time.Until(lab.NowFunc()()); d < 30*24*time.Hour-time.Minute || d > 30*24*time.Hour+time.Minute {
		t.Fatalf("lab clock is %v ahead, want the 30 days of the offset file", d)
	}
}

type memSettings map[string]string

func (m memSettings) Get(_ context.Context, k string) (string, bool, error) {
	v, ok := m[k]
	return v, ok, nil
}
func (m memSettings) Set(_ context.Context, k, v string) error { m[k] = v; return nil }

type nopWNet struct{}

func (nopWNet) Add(string, string, string, bool) error { return nil }
func (nopWNet) Cancel(string, bool) error              { return nil }

// TestLabWiring_NASOnThisMachine: under nas_local_ok the TEST-NET-1 NAS on this machine is another machine
// to the guard and the shutdown step runs (the product's exact shutdown arguments), while loopback and the
// computer name stay local; wake packets go to wake_addr only.
func TestLabWiring_NASOnThisMachine(t *testing.T) {
	s := useLab(t)
	const nasIP = "192.0.2.10"

	var sentTo []string
	var ran [][]string
	d := labNASDeps(nas.Deps{
		LocalAddrs: func() ([]net.IP, string, error) {
			return []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP(nasIP), net.ParseIP("10.1.2.3")}, "LABPC", nil
		},
		SendUDP: func(addr string, _ []byte) error { sentTo = append(sentTo, addr); return nil },
		RunTool: func(_ context.Context, name string, args []string, _ time.Duration) winsys.ToolResult {
			ran = append(ran, append([]string{name}, args...))
			return winsys.ToolResult{}
		},
		Dial:     func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("closed") },
		Sleep:    func(context.Context, time.Duration) error { return nil },
		WNet:     nopWNet{},
		Settings: memSettings{"nas_woken_by_us": time.Now().Format(time.RFC3339)},
		Now:      time.Now,
	})

	smb, err := nas.New(nas.Options{Path: `\\` + nasIP + `\aam_sim_L00_nas`, ShutdownAfterBackup: true, Deps: d})
	if err != nil {
		t.Fatal(err)
	}
	for root, want := range map[string]bool{`\\` + nasIP + `\x`: false, `\\127.0.0.1\x`: true, `\\10.1.2.3\x`: true, `\\LABPC\x`: true, `\\localhost\x`: true} {
		if got, err := smb.DestIsLocal(context.Background(), root); err != nil || got != want {
			t.Errorf("DestIsLocal(%s) = %v, %v; want %v", root, got, err, want)
		}
	}

	res, err := smb.Finish(context.Background(), nas.FinishInput{AllPassesGood: true})
	if err != nil || !res.Attempted || !res.Verified || res.Skipped != "" {
		t.Fatalf("Finish = %+v, %v; want the shutdown run and verified", res, err)
	}
	want := append([]string{"shutdown"}, nas.ShutdownArgs(nasIP)...)
	if len(ran) != 1 || fmt.Sprint(ran[0]) != fmt.Sprint(want) {
		t.Fatalf("tools run = %q, want exactly %q", ran, want)
	}

	if err := d.SendUDP("192.168.1.255:9", []byte("magic")); err != nil || len(sentTo) != 1 || sentTo[0] != s.WakeAddr {
		t.Fatalf("wake packet went to %q (err %v), want only %s", sentTo, err, s.WakeAddr)
	}
}

// TestLabWiring_NoWakeAddrNoBroadcast: with wake_addr empty a lab refuses the wake send.
func TestLabWiring_NoWakeAddrNoBroadcast(t *testing.T) {
	s := useLab(t)
	s.WakeAddr = ""
	called := false
	d := labNASDeps(nas.Deps{SendUDP: func(string, []byte) error { called = true; return nil }})
	if err := d.SendUDP("192.168.1.255:9", []byte("magic")); err == nil || called {
		t.Fatalf("send without wake_addr: err %v, inner called %v; want a refusal", err, called)
	}
}
