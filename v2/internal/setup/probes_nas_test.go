package setup_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"aam/internal/setup"
	"aam/internal/testsupport/fakewin"
	"aam/internal/winsys"
)

// Fixture values. The NAS sits at 192.168.1.50 (ARP entry set); this PC has NIC 192.168.1.20/24.
const (
	testNASHost = "nas.test"
	testNASIP   = "192.168.1.50"
	testNASMAC  = "AA:BB:CC:DD:EE:FF"
	testNICCIDR = "192.168.1.20/24"
	testPCName  = "AAM-TEST-PC"
	testShare   = `\\nas.test\aam`
	testNASPath = `\\nas.test\aam\backups`
	testNASDial = "nas.test:445"
)

// fakeShutdownExitAccepted is exit 1116 (ERROR_NO_SHUTDOWN_IN_PROGRESS): the remote shutdown
// service is reachable and the identity is accepted.
const fakeShutdownExitAccepted = 1116

var discardLog = slog.New(slog.NewTextHandler(io.Discard, nil))

// memSecrets is an in-memory setup.SecretGetter (cloud.SecretGetter and nas.SecretGetter).
type memSecrets map[string]string

func (m memSecrets) Get(name string) (string, error) {
	v, ok := m[name]
	if !ok {
		return "", fmt.Errorf("no secret %q", name)
	}
	return v, nil
}

// recordingFS wraps a CanaryFS and records every operation by base name; create and
// remove can be made to fail with an injected error (the operation is then not forwarded).
type recordingFS struct {
	inner     setup.CanaryFS
	ops       []string // "create <name>", "read <name>", "remove <name>", "readdir"
	createErr error
	removeErr error
}

func (r *recordingFS) Create(p string, data []byte) error {
	r.ops = append(r.ops, "create "+baseName(p))
	if r.createErr != nil {
		return r.createErr
	}
	return r.inner.Create(p, data)
}

func (r *recordingFS) ReadFile(p string) ([]byte, error) {
	r.ops = append(r.ops, "read "+baseName(p))
	return r.inner.ReadFile(p)
}

func (r *recordingFS) Remove(p string) error {
	r.ops = append(r.ops, "remove "+baseName(p))
	if r.removeErr != nil {
		return r.removeErr
	}
	return r.inner.Remove(p)
}

func (r *recordingFS) ReadDir(dir string) ([]string, error) {
	r.ops = append(r.ops, "readdir")
	return r.inner.ReadDir(dir)
}

// mappedFS maps the UNC folder onto a local temp dir so the real os-backed CanaryFS can
// run the canary against files (D-039: tests may use local real resources).
type mappedFS struct {
	unc, dir string
	base     setup.CanaryFS
}

func (m mappedFS) local(p string) string {
	rest := strings.ReplaceAll(strings.TrimPrefix(p, m.unc), `\`, "/")
	return filepath.Join(m.dir, filepath.FromSlash(rest))
}

func (m mappedFS) Create(p string, data []byte) error { return m.base.Create(m.local(p), data) }
func (m mappedFS) ReadFile(p string) ([]byte, error)  { return m.base.ReadFile(m.local(p)) }
func (m mappedFS) Remove(p string) error              { return m.base.Remove(m.local(p)) }
func (m mappedFS) ReadDir(dir string) ([]string, error) {
	return m.base.ReadDir(m.local(dir))
}

func baseName(p string) string {
	return p[strings.LastIndexAny(p, `\/`)+1:]
}

// nasFixture wires ProbeDeps to fakewin (WNet, ports, ARP, tools) and a mapped share folder.
type nasFixture struct {
	t         *testing.T
	fw        *fakewin.FW
	fs        *recordingFS
	dir       string // local folder that testNASPath maps to
	saved     map[string]string
	nasIP     string
	lookupErr error
	deps      setup.ProbeDeps
	in        setup.ProbeInput
}

func newNASFixture(t *testing.T) *nasFixture {
	t.Helper()
	f := &nasFixture{t: t, dir: t.TempDir(), saved: map[string]string{}, nasIP: testNASIP}
	f.fw = fakewin.New(t, nil)
	f.fw.SetARP(testNASIP, testNASMAC)
	f.fs = &recordingFS{inner: mappedFS{unc: testNASPath, dir: f.dir, base: &setup.OSCanaryFS{}}}
	f.deps = setup.ProbeDeps{
		Dial:    f.fw.Dial,
		WNet:    f.fw,
		ARP:     f.fw,
		RunTool: f.fw.RunSystemTool,
		LookupIP: func(_ context.Context, _ string) ([]net.IP, error) {
			if f.lookupErr != nil {
				return nil, f.lookupErr
			}
			return []net.IP{net.ParseIP(f.nasIP)}, nil
		},
		LocalCIDRs:   func() ([]string, error) { return []string{testNICCIDR}, nil },
		ComputerName: testPCName,
		FS:           f.fs,
		SaveSecret: func(name, value string) error {
			f.saved[name] = value
			return nil
		},
		Log: discardLog,
	}
	f.in = setup.ProbeInput{NASEnabled: true, NASPath: testNASPath, ScratchDir: t.TempDir()}
	return f
}

// acceptShutdown scripts the shutdown probe answer "reachable, identity accepted" (exit 1116).
func (f *nasFixture) acceptShutdown() {
	f.fw.ScriptTool("shutdown", winsys.ToolResult{Exit: fakeShutdownExitAccepted})
}

func (f *nasFixture) run() setup.ProbeReport {
	f.t.Helper()
	return setup.RunProbes(context.Background(), f.deps, f.in)
}

// shutdownCalls returns the recorded shutdown tool invocations.
func (f *nasFixture) shutdownCalls() []fakewin.Call {
	var out []fakewin.Call
	for _, c := range f.fw.Calls("Tool") {
		if c.Name == "shutdown" {
			out = append(out, c)
		}
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestSET070_NASOKAsServiceIdentity: the first probe is the service identity (empty user);
// success keeps nas.username empty and stores no password.
func TestSET070_NASOKAsServiceIdentity(t *testing.T) {
	f := newNASFixture(t)
	f.acceptShutdown()
	r := f.run()

	wnet := f.fw.Calls("WNet")
	if len(wnet) == 0 {
		t.Fatal("no WNet connect attempted; the identity probe must run first")
	}
	if got, want := wnet[0].Args, []string{testShare, "", "false"}; !equalStrings(got, want) {
		t.Errorf("first WNet call = %v, want service identity %v", got, want)
	}
	if r.NASUsername != "" {
		t.Errorf("NASUsername = %q, want empty (service identity)", r.NASUsername)
	}
	if _, ok := f.saved["nas_password"]; ok {
		t.Error("nas_password stored although the service identity worked")
	}
	if r.NASFault != "" {
		t.Errorf("NASFault = %q, want none", r.NASFault)
	}
}

// TestSET071_NASNeedsOwnUser: the service identity is refused (AAM-NAS-03), the answers carry
// a user; the probe repeats with explicit credentials and stores them.
func TestSET071_NASNeedsOwnUser(t *testing.T) {
	f := newNASFixture(t)
	f.acceptShutdown()
	f.fw.ScriptAdd(testShare, 5) // ERROR_ACCESS_DENIED for the service identity
	f.in.NASUser = "nas-user"
	f.in.NASPassword = "pw-SECRET-9"
	r := f.run()

	wnet := f.fw.Calls("WNet")
	if len(wnet) < 2 {
		t.Fatalf("WNet calls = %d, want the identity attempt and an explicit retry", len(wnet))
	}
	// F-7: the bare name is qualified with the NAS host for WNet; the stored nas.username stays as given.
	if got, want := wnet[len(wnet)-1].Args, []string{testShare, `nas.test\nas-user`, "true"}; !equalStrings(got, want) {
		t.Errorf("explicit WNet call = %v, want %v", got, want)
	}
	if r.NASUsername != "nas-user" {
		t.Errorf("NASUsername = %q, want nas-user", r.NASUsername)
	}
	if !r.NASPasswordStored || f.saved["nas_password"] != "pw-SECRET-9" {
		t.Errorf("nas_password not stored (stored=%v, saved=%v)", r.NASPasswordStored, f.saved["nas_password"] != "")
	}
	if strings.Contains(r.Report, "pw-SECRET-9") {
		t.Error("NAS password leaked into the report")
	}
	if r.Exit != 0 {
		t.Errorf("Exit = %d, want 0", r.Exit)
	}
}

// TestSET072_NASRefusesNoUser: the service identity is refused and no user was given: exit 1.
func TestSET072_NASRefusesNoUser(t *testing.T) {
	f := newNASFixture(t)
	f.fw.ScriptAdd(testShare, 5)
	r := f.run()

	if r.Exit != 1 {
		t.Errorf("Exit = %d, want 1", r.Exit)
	}
	if !r.NeedsNASUser {
		t.Error("NeedsNASUser = false, want true")
	}
	if !strings.Contains(r.Report, "Give a NAS user") {
		t.Errorf("report lacks %q: %q", "Give a NAS user", r.Report)
	}
	if _, ok := f.saved["nas_password"]; ok {
		t.Error("nas_password stored without a NAS user")
	}
}

// TestSET073_ARPResolvesMAC: SendARP answers for the NAS; nas.wol.mac and the subnet
// broadcast are set from the NIC that shares the NAS subnet.
func TestSET073_ARPResolvesMAC(t *testing.T) {
	f := newNASFixture(t)
	f.acceptShutdown()
	r := f.run()

	if r.WoLMAC != testNASMAC {
		t.Errorf("WoLMAC = %q, want %q", r.WoLMAC, testNASMAC)
	}
	if r.WoLBroadcast != "192.168.1.255" {
		t.Errorf("WoLBroadcast = %q, want 192.168.1.255", r.WoLBroadcast)
	}
	if !r.WoLEnabled {
		t.Error("WoLEnabled = false, want true")
	}
}

// TestSET074_ARPFailsWoLOff: no ARP answer; Wake-on-LAN is off with a report line, install not failed.
func TestSET074_ARPFailsWoLOff(t *testing.T) {
	f := newNASFixture(t)
	f.acceptShutdown()
	f.nasIP = "192.168.1.99" // no ARP entry for this address
	r := f.run()

	if r.WoLEnabled {
		t.Error("WoLEnabled = true, want false when ARP fails")
	}
	if r.WoLMAC != "" {
		t.Errorf("WoLMAC = %q, want empty", r.WoLMAC)
	}
	if !strings.Contains(r.Report, "Wake-on-LAN is off. To turn it on, type the MAC address in Settings") {
		t.Errorf("report lacks the Wake-on-LAN line: %q", r.Report)
	}
	if r.Exit != 0 {
		t.Errorf("Exit = %d, want 0", r.Exit)
	}
}

// TestSET075_BroadcastFor: directed broadcast of host CIDRs.
func TestSET075_BroadcastFor(t *testing.T) {
	cases := []struct{ cidr, want string }{
		{"192.168.1.20/24", "192.168.1.255"},
		{"10.0.5.7/16", "10.0.255.255"},
		{"172.16.1.1/20", "172.16.15.255"},
	}
	for _, c := range cases {
		t.Run(c.cidr, func(t *testing.T) {
			got, err := setup.BroadcastFor(c.cidr)
			if err != nil {
				t.Fatalf("BroadcastFor(%q) error: %v", c.cidr, err)
			}
			if got != c.want {
				t.Errorf("BroadcastFor(%q) = %q, want %q", c.cidr, got, c.want)
			}
		})
	}
}

// TestSET076_ProbeShutdownRefused: the exit-code table of the abort probe.
func TestSET076_ProbeShutdownRefused(t *testing.T) {
	cases := []struct {
		name    string
		res     winsys.ToolResult
		refused bool
		warn    bool
	}{
		{"1116 accepted", winsys.ToolResult{Exit: 1116}, false, false},
		{"5 access denied", winsys.ToolResult{Exit: 5}, true, false},
		{"53 path not found", winsys.ToolResult{Exit: 53}, true, false},
		{"1722 rpc unavailable", winsys.ToolResult{Exit: 1722}, true, false},
		{"spawn error", winsys.ToolResult{SpawnErr: errors.New("spawn failed")}, true, false},
		{"0 unexpected", winsys.ToolResult{Exit: 0}, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newNASFixture(t)
			f.fw.ScriptTool("shutdown", c.res)
			refused, warn, err := setup.ProbeShutdownRefused(context.Background(), f.deps, testNASHost)
			if err != nil {
				t.Fatalf("ProbeShutdownRefused error: %v", err)
			}
			if refused != c.refused {
				t.Errorf("refused = %v, want %v", refused, c.refused)
			}
			if (warn != "") != c.warn {
				t.Errorf("warn = %q, want a WARN=%v", warn, c.warn)
			}
			calls := f.shutdownCalls()
			if len(calls) != 1 {
				t.Fatalf("shutdown calls = %d, want exactly 1", len(calls))
			}
			if want := []string{"/m", `\\nas.test`, "/a"}; !equalStrings(calls[0].Args, want) {
				t.Errorf("shutdown argv = %v, want the abort probe %v", calls[0].Args, want)
			}
		})
	}
}

// TestSET077_NonWindowsNASStaysOn: a NAS that refuses the abort probe is marked as not shut
// down remotely; the report says it stays on.
func TestSET077_NonWindowsNASStaysOn(t *testing.T) {
	f := newNASFixture(t)
	f.fw.ScriptTool("shutdown", winsys.ToolResult{Exit: 5})
	f.in.ShutdownAfterBackup = true
	r := f.run()

	if r.ShutdownAfterBackup {
		t.Error("ShutdownAfterBackup = true, want false for a NAS that refuses /a")
	}
	if !strings.Contains(r.Report, "This NAS cannot be shut down remotely. It stays on") {
		t.Errorf("report lacks the stay-on text: %q", r.Report)
	}
}

// TestSET078_RealShutdownNeverSent: across every probe path the only shutdown argv ever
// recorded is the abort form; no /s is sent.
func TestSET078_RealShutdownNeverSent(t *testing.T) {
	// wantProbe: the shutdown probe must run on this path (precondition, so the test cannot
	// pass by doing nothing); false where the NAS is never reached or the run stops earlier.
	scenarios := []struct {
		name      string
		setup     func(f *nasFixture)
		wantProbe bool
	}{
		{"accepted", func(f *nasFixture) { f.acceptShutdown() }, true},
		{"refused", func(f *nasFixture) { f.fw.ScriptTool("shutdown", winsys.ToolResult{Exit: 5}) }, true},
		{"nas off", func(f *nasFixture) { f.fw.ScriptDial(testNASDial, false) }, false},
		{"arp fails", func(f *nasFixture) { f.acceptShutdown(); f.nasIP = "192.168.1.99" }, true},
		{"identity refused no user", func(f *nasFixture) { f.fw.ScriptAdd(testShare, 5) }, false},
		{"canary denied", func(f *nasFixture) {
			f.acceptShutdown()
			f.fs.createErr = fmt.Errorf("create: %w", syscall.Errno(5))
		}, true},
	}
	for _, s := range scenarios {
		t.Run(s.name, func(t *testing.T) {
			f := newNASFixture(t)
			s.setup(f)
			f.in.ShutdownAfterBackup = true
			f.run()

			if s.wantProbe && len(f.shutdownCalls()) == 0 {
				t.Fatal("the shutdown probe never ran on this path; the abort probe is required")
			}

			for _, c := range f.shutdownCalls() {
				for _, a := range c.Args {
					if a == "/s" || a == "/r" || a == "/t" {
						t.Errorf("shutdown argv %v contains %q; the real shutdown must never be sent", c.Args, a)
					}
				}
				if want := []string{"/m", `\\nas.test`, "/a"}; !equalStrings(c.Args, want) {
					t.Errorf("shutdown argv = %v, want only the abort probe %v", c.Args, want)
				}
			}
		})
	}
}

// TestSET079_NASOffDegrades: port 445 closed at install time; every NAS probe degrades to a
// WARN, nothing is connected or written, and install does not fail.
func TestSET079_NASOffDegrades(t *testing.T) {
	f := newNASFixture(t)
	f.fw.ScriptDial(testNASDial, false)
	r := f.run()

	if r.Exit != 0 {
		t.Errorf("Exit = %d, want 0 when the NAS is off", r.Exit)
	}
	if !r.NASOff {
		t.Error("NASOff = false, want true")
	}
	if len(f.fw.Calls("WNet")) != 0 {
		t.Errorf("WNet calls = %v, want none while the NAS is off", f.fw.Calls("WNet"))
	}
	if len(f.fs.ops) != 0 {
		t.Errorf("share operations = %v, want none while the NAS is off", f.fs.ops)
	}
	if len(f.shutdownCalls()) != 0 {
		t.Errorf("shutdown calls = %d, want none while the NAS is off", len(f.shutdownCalls()))
	}
	if r.WoLEnabled {
		t.Error("WoLEnabled = true, want false while the NAS is off")
	}
	if len(r.Warnings) == 0 {
		t.Error("no WARN recorded for the NAS being off")
	}
}

// TestGuard_ShutdownProbeRefusesThisMachine (extra, owner rule: never power off this PC):
// a NAS host that is this machine is never probed with the shutdown tool.
func TestGuard_ShutdownProbeRefusesThisMachine(t *testing.T) {
	cases := []struct {
		name string
		ip   string
		host string
	}{
		{"host resolves to this NIC", "192.168.1.20", testNASHost},
		{"host resolves to loopback", "127.0.0.1", testNASHost},
		{"host name is this computer", testNASIP, strings.ToLower(testPCName)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newNASFixture(t)
			f.nasIP = c.ip
			f.acceptShutdown()
			_, _, err := setup.ProbeShutdownRefused(context.Background(), f.deps, c.host)
			if !errors.Is(err, setup.ErrShutdownLocalHost) {
				t.Errorf("error = %v, want ErrShutdownLocalHost", err)
			}
			if n := len(f.shutdownCalls()); n != 0 {
				t.Errorf("shutdown tool ran %d time(s) against this machine", n)
			}
		})
	}
}

// TestGuard_ShutdownProbeFailsClosedOnLookup (extra): a DNS failure never lets the probe run.
func TestGuard_ShutdownProbeFailsClosedOnLookup(t *testing.T) {
	// Control: a resolvable, non-local NAS is probed (the guard must not block every host).
	control := newNASFixture(t)
	control.acceptShutdown()
	if _, _, err := setup.ProbeShutdownRefused(context.Background(), control.deps, testNASHost); err != nil {
		t.Fatalf("control: non-local NAS refused: %v", err)
	}
	if n := len(control.shutdownCalls()); n != 1 {
		t.Fatalf("control: shutdown calls = %d, want the abort probe once", n)
	}

	f := newNASFixture(t)
	f.acceptShutdown()
	f.lookupErr = errors.New("no such host")
	_, _, err := setup.ProbeShutdownRefused(context.Background(), f.deps, testNASHost)
	if err == nil {
		t.Error("error = nil, want refusal when the host cannot be resolved")
	}
	if n := len(f.shutdownCalls()); n != 0 {
		t.Errorf("shutdown tool ran %d time(s) with an unresolved host", n)
	}
}
