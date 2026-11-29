package nas

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/core/target"
	"aam/internal/secrets"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/fakeclock"
	"aam/internal/testsupport/fakewin"
	"aam/internal/winsys"
)

// Shared fixture for connect_test.go and wake_test.go. Names are prefixed nasTest/rig so they
// do not collide with helpers in the other test files of this package.

const (
	nasTestPath       = `\\10.0.0.5\b\Data`
	nasTestShareRoot  = `\\10.0.0.5\b`
	nasTestAddr445    = "10.0.0.5:445"
	nasTestMAC        = "00:11:22:AA:BB:CC"
	nasTestBroadcast  = "192.168.1.255"
	nasTestBcastAddr  = "192.168.1.255:9"
	nasTestFlagKey    = "nas_woken_by_us"
	nasTestPassKey    = "nas_password"
	nasTestSeededFlag = "2026-11-26T10:00:00+05:30"
)

// nasTestIST is Asia/Kolkata with a fixed offset, so the test does not depend on tzdata.
var nasTestIST = time.FixedZone("IST", 5*60*60+30*60)

// nasTestStart is the fake clock at the start of every Prepare in this file.
var nasTestStart = time.Date(2026, 11, 27, 1, 0, 0, 0, nasTestIST)

// udpSend is one SendUDP call as the fake received it.
type udpSend struct {
	addr    string
	payload []byte
}

// wnetOp is one WNet call. The password is kept here (test memory only) so the tests can
// check that it reaches Add; fakewin itself never records it.
type wnetOp struct {
	op       string // "Add" or "Cancel"
	remote   string
	user     string
	password string
	explicit bool // Add only
	force    bool // Cancel only
}

// recordingWNet records every call in order and delegates the result to fakewin.
type recordingWNet struct {
	fw  *fakewin.FW
	ops []wnetOp
}

func (w *recordingWNet) Add(remote, user, password string, explicit bool) error {
	w.ops = append(w.ops, wnetOp{op: "Add", remote: remote, user: user, password: password, explicit: explicit})
	return w.fw.Add(remote, user, password, explicit)
}

func (w *recordingWNet) Cancel(remote string, force bool) error {
	w.ops = append(w.ops, wnetOp{op: "Cancel", remote: remote, force: force})
	return w.fw.Cancel(remote, force)
}

// fakeSettings is an in-memory nas_woken_by_us store. Every Set attempt is appended to the
// shared event list as "set:<key>=<value>" so ordering against packets and sleeps is testable.
type fakeSettings struct {
	values map[string]string
	setErr error
	events *[]string
}

func newFakeSettings(events *[]string) *fakeSettings {
	return &fakeSettings{values: map[string]string{}, events: events}
}

func (f *fakeSettings) Get(_ context.Context, key string) (string, bool, error) {
	v, ok := f.values[key]
	return v, ok, nil
}

func (f *fakeSettings) Set(_ context.Context, key, value string) error {
	if f.events != nil {
		*f.events = append(*f.events, "set:"+key+"="+value)
	}
	if f.setErr != nil {
		return f.setErr
	}
	f.values[key] = value
	return nil
}

// fakeSecrets returns value or err and records the names asked for.
type fakeSecrets struct {
	value string
	err   error
	names []string
}

func (f *fakeSecrets) Get(name string) (string, error) {
	f.names = append(f.names, name)
	return f.value, f.err
}

// nasRig wires an SMB target to fakes: fakewin for WNet and port 445, a fake clock whose
// Sleep advances it instantly, a recording SendUDP and an in-memory store.
type nasRig struct {
	t        *testing.T
	clock    *fakeclock.Clock
	fw       *fakewin.FW
	wnet     *recordingWNet
	settings *fakeSettings
	secrets  *fakeSecrets
	events   []string
	udp      []udpSend
	udpErr   func(n int) error // n is the 1-based send index
	cancel   context.CancelFunc
	cancelOn func(d time.Duration, udpSent int) bool // fake Sleep calls cancel when this is true
	logBuf   *bytes.Buffer
	log      *slog.Logger
	smb      *SMB
}

// newNASRig builds a target with the default options (service identity, WoL on, NAS on
// the wire). mut may change Options before New. Port 445 is open unless a test scripts it.
func newNASRig(t *testing.T, mut func(*Options)) *nasRig {
	t.Helper()
	r := &nasRig{t: t, logBuf: &bytes.Buffer{}}
	r.clock = fakeclock.New(nasTestStart)
	r.fw = fakewin.New(t, r.clock)
	r.wnet = &recordingWNet{fw: r.fw}
	r.settings = newFakeSettings(&r.events)
	r.secrets = &fakeSecrets{}
	r.log = slog.New(slog.NewTextHandler(r.logBuf, nil))
	o := Options{
		Path:                  nasTestPath,
		SourceMode:            "fy",
		WoLEnabled:            true,
		WoLMAC:                nasTestMAC,
		WoLBroadcast:          nasTestBroadcast,
		VersionsRetentionDays: 90,
		Deps: Deps{
			DiskFree: diskfree.Fake,
			Now:      r.clock.Now,
			Sleep:    r.sleep,
			Dial:     r.fw.Dial,
			SendUDP:  r.sendUDP,
			WNet:     r.wnet,
			Settings: r.settings,
			Secrets:  r.secrets,
			Log:      r.log,
		},
	}
	if mut != nil {
		mut(&o)
	}
	s, err := New(o)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	r.smb = s
	return r
}

// sleep is the fake Sleep: it records the duration, advances the fake clock and never blocks.
func (r *nasRig) sleep(ctx context.Context, d time.Duration) error {
	r.events = append(r.events, "sleep:"+d.String())
	r.clock.Advance(d)
	if r.cancelOn != nil && r.cancelOn(d, len(r.udp)) && r.cancel != nil {
		r.cancel()
	}
	return ctx.Err()
}

// sendUDP is the fake SendUDP: it records the packet and returns udpErr's verdict.
func (r *nasRig) sendUDP(addr string, payload []byte) error {
	r.udp = append(r.udp, udpSend{addr: addr, payload: append([]byte(nil), payload...)})
	r.events = append(r.events, "udp:"+addr)
	if r.udpErr != nil {
		return r.udpErr(len(r.udp))
	}
	return nil
}

// script445 scripts port 445 dial answers: T = open, F = closed. The last answer repeats.
func (r *nasRig) script445(pattern string) {
	answers := make([]bool, 0, len(pattern))
	for _, c := range pattern {
		answers = append(answers, c == 'T')
	}
	r.fw.ScriptDial(nasTestAddr445, answers...)
}

// addOps returns the WNet Add calls in order.
func (r *nasRig) addOps() []wnetOp {
	var out []wnetOp
	for _, op := range r.wnet.ops {
		if op.op == "Add" {
			out = append(out, op)
		}
	}
	return out
}

// sleepEvents returns every sleep in order as "sleep:<duration>".
func (r *nasRig) sleepEvents() []string {
	var out []string
	for _, e := range r.events {
		if strings.HasPrefix(e, "sleep:") {
			out = append(out, e)
		}
	}
	return out
}

// sleepCount counts the sleeps of exactly duration d.
func (r *nasRig) sleepCount(d time.Duration) int {
	n := 0
	for _, e := range r.sleepEvents() {
		if e == "sleep:"+d.String() {
			n++
		}
	}
	return n
}

// flagWrites returns the value of every nas_woken_by_us Set attempt, in order.
func (r *nasRig) flagWrites() []string {
	var out []string
	prefix := "set:" + nasTestFlagKey + "="
	for _, e := range r.events {
		if strings.HasPrefix(e, prefix) {
			out = append(out, strings.TrimPrefix(e, prefix))
		}
	}
	return out
}

// indexOf returns the first event index matching pred, or -1.
func (r *nasRig) indexOf(pred func(string) bool) int {
	for i, e := range r.events {
		if pred(e) {
			return i
		}
	}
	return -1
}

// expectFault checks that err is a *target.FaultError with the given code and retryability.
func expectFault(t *testing.T, err error, code string, retryable bool) *target.FaultError {
	t.Helper()
	var fe *target.FaultError
	if !errors.As(err, &fe) {
		t.Fatalf("error = %v (%T), want *target.FaultError %s", err, err, code)
	}
	if fe.Code != code {
		t.Errorf("fault code = %q, want %q (detail %q)", fe.Code, code, fe.Detail)
	}
	if fe.Retryable != retryable {
		t.Errorf("Retryable = %v, want %v (code %s)", fe.Retryable, retryable, code)
	}
	return fe
}

// realSleep is the production-like Sleep for the env-gated integration tests.
func realSleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// NAS-019: with nas.username "" the share is added with NULL user and password (the service
// identity, OD3) and the password is never read.
func TestNAS019_ServiceIdentityConnect(t *testing.T) {
	r := newNASRig(t, nil)
	if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	want := []wnetOp{{op: "Add", remote: nasTestShareRoot, user: "", password: "", explicit: false}}
	if got := r.addOps(); !reflect.DeepEqual(got, want) {
		t.Errorf("WNet Add calls = %+v, want %+v", got, want)
	}
	if len(r.secrets.names) != 0 {
		t.Errorf("Secrets.Get called for %v; the service identity must not read the password", r.secrets.names)
	}
}

// NAS-020: explicit credentials add the share with the stored password and explicit=true.
func TestNAS020_ExplicitCredentialsConnect(t *testing.T) {
	r := newNASRig(t, func(o *Options) { o.Username = `NAS\aam` })
	r.secrets.value = "pw"
	if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	want := []wnetOp{{op: "Add", remote: nasTestShareRoot, user: `NAS\aam`, password: "pw", explicit: true}}
	if got := r.addOps(); !reflect.DeepEqual(got, want) {
		t.Errorf("WNet Add calls = %+v, want %+v", got, want)
	}
	if !reflect.DeepEqual(r.secrets.names, []string{nasTestPassKey}) {
		t.Errorf("Secrets.Get names = %v, want [%s]", r.secrets.names, nasTestPassKey)
	}
}

// NAS-021: a missing password is NAS-03 (no retry); an unreadable secrets store is SYS-14.
// Neither reaches WNet.Add.
func TestNAS021_PasswordMissingOrUnreadable(t *testing.T) {
	cases := []struct {
		name  string
		value string
		err   error
		code  string
	}{
		{name: "empty password", value: "", err: nil, code: "AAM-NAS-03"},
		{name: "unreadable store", value: "", err: secrets.ErrUnreadable, code: "AAM-SYS-14"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newNASRig(t, func(o *Options) { o.Username = `NAS\aam` })
			r.secrets.value = tc.value
			r.secrets.err = tc.err
			err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{})
			expectFault(t, err, tc.code, false)
			if n := len(r.addOps()); n != 0 {
				t.Errorf("WNet Add calls = %d, want 0 when the password is unavailable", n)
			}
		})
	}
}

// NAS-022: error 1219 (session credential conflict) cancels the share with force once, then
// adds it again, and that second Add succeeds.
func TestNAS022_Error1219ThenOK(t *testing.T) {
	r := newNASRig(t, func(o *Options) { o.Username = `NAS\aam` })
	r.secrets.value = "pw"
	r.fw.ScriptAdd(nasTestShareRoot, 1219)
	if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	want := []wnetOp{
		{op: "Add", remote: nasTestShareRoot, user: `NAS\aam`, password: "pw", explicit: true},
		{op: "Cancel", remote: nasTestShareRoot, force: true},
		{op: "Add", remote: nasTestShareRoot, user: `NAS\aam`, password: "pw", explicit: true},
	}
	if !reflect.DeepEqual(r.wnet.ops, want) {
		t.Errorf("WNet calls = %+v, want %+v", r.wnet.ops, want)
	}
}

// RedactValues carries the NAS password so command logs mask it (decision D-045). It has no
// spec test ID; it is covered here because the password lives in this connect half.
func TestRedactValuesCarriesNASPassword(t *testing.T) {
	r := newNASRig(t, func(o *Options) { o.Username = `NAS\aam` })
	r.secrets.value = "pw-secret-123"
	if got := r.smb.RedactValues(); len(got) != 0 {
		t.Fatalf("RedactValues before Prepare = %v, want none", got)
	}
	if err := r.smb.Prepare(context.Background(), r.log, target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	found := false
	for _, v := range r.smb.RedactValues() {
		if v == "pw-secret-123" {
			found = true
		}
	}
	if !found {
		t.Errorf("RedactValues = %v, want it to contain the NAS password", r.smb.RedactValues())
	}
}

// nasIntEnv reads the VM share settings for the env-gated integration tests. Without them the
// test skips: these run on the Windows VM only (spec 12 s13, M3 section 2).
func nasIntEnv(t *testing.T) (path, user, pass string) {
	t.Helper()
	path, user, pass = os.Getenv("AAM_INT_NAS_PATH"), os.Getenv("AAM_INT_NAS_USER"), os.Getenv("AAM_INT_NAS_PASSWORD")
	if path == "" || user == "" || pass == "" {
		t.Skip("needs AAM_INT_NAS_PATH, AAM_INT_NAS_USER and AAM_INT_NAS_PASSWORD (VM share)")
	}
	return path, user, pass
}

// INT-NAS-001 (VM share): a pre-existing connection to the same share with other credentials
// makes the first Add return 1219; Prepare cancels it and retries.
func TestINT_NAS_001_WNetExplicitAfterOtherCredentials(t *testing.T) {
	path, user, pass := nasIntEnv(t)
	otherUser, otherPass := os.Getenv("AAM_INT_NAS_OTHER_USER"), os.Getenv("AAM_INT_NAS_OTHER_PASSWORD")
	if otherUser == "" || otherPass == "" {
		t.Skip("needs AAM_INT_NAS_OTHER_USER and AAM_INT_NAS_OTHER_PASSWORD for the pre-connection")
	}
	u, err := parseUNC(path)
	if err != nil {
		t.Fatalf("parseUNC(%q): %v", path, err)
	}
	if err := (winsys.RealWNet{}).Add(u.ShareRoot, otherUser, otherPass, true); err != nil {
		t.Fatalf("pre-connect with other credentials: %v", err)
	}
	t.Cleanup(func() { _ = (winsys.RealWNet{}).Cancel(u.ShareRoot, true) })

	s, err := New(Options{
		Path:       path,
		Username:   user,
		SourceMode: "fy",
		Deps: Deps{
			DiskFree: diskfree.Fake,
			Sleep:    realSleep,
			Dial:     winsys.RealPorts{}.Dial,
			WNet:     winsys.RealWNet{},
			Settings: newFakeSettings(new([]string)),
			Secrets:  &fakeSecrets{value: pass},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := s.Prepare(context.Background(), slog.Default(), target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare after 1219 cancel and retry: %v", err)
	}
}

// INT-NAS-002 (VM, service identity): after Prepare the WNet session is visible to a child
// process, so rclone lsjson on the UNC root exits 0 (SPK-26). Needs AAM_INT_RCLONE too.
func TestINT_NAS_002_SessionInheritedByRclone(t *testing.T) {
	path, user, pass := nasIntEnv(t)
	rclone := os.Getenv("AAM_INT_RCLONE")
	if rclone == "" {
		t.Skip("needs AAM_INT_RCLONE (path to rclone.exe)")
	}
	s, err := New(Options{
		Path:       path,
		Username:   user,
		SourceMode: "fy",
		Deps: Deps{
			DiskFree: diskfree.Fake,
			Sleep:    realSleep,
			Dial:     winsys.RealPorts{}.Dial,
			WNet:     winsys.RealWNet{},
			Settings: newFakeSettings(new([]string)),
			Secrets:  &fakeSecrets{value: pass},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := s.Prepare(context.Background(), slog.Default(), target.PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	// The product passes Remote (not Root) to rclone; for a bare share root that carries the
	// trailing backslash rclone 1.76.0 needs on Windows.
	remote := s.Remote(target.Pass{})
	out, err := exec.CommandContext(ctx, rclone, "lsjson", remote).CombinedOutput()
	if err != nil {
		t.Fatalf("rclone lsjson %s: %v\n%s", remote, err, out)
	}
}
