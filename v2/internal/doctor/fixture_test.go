package doctor

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/core/sched"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/rclone"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/tempenv"
	"aam/internal/winsys"
)

// fixedNow is the clock every fixture starts from (IST, a Saturday in FY 2026-27).
var fixedNow = time.Date(2026, time.November, 28, 18, 0, 0, 0, buildinfo.IST())

// secretsCipherPrefix matches the test cipher of testsupport/tempenv (unexported there).
const secretsCipherPrefix = "TESTCIPHER:"

// goodACLText is an icacls listing of Root that satisfies s6.2 row 7.
const goodACLText = `C:\aam NT AUTHORITY\SYSTEM:(OI)(CI)(F)
         BUILTIN\Administrators:(OI)(CI)(F)

Successfully processed 1 files; Failed processing 0 files
`

// c24aIDs lists every row of spec s6.2 that C24a implements (local, service and core rows).
// Rows 20-35 and 37 are C24b (cloud, mail) or M3 (NAS).
var c24aIDs = []string{
	"version", "elevated", "config", "secrets", "database", "runtime_disk", "root_acl",
	"log_folders", "source_folder", "backup_privilege", "service", "heartbeat", "watchdog_task",
	"event_source", "firewall", "tls_cert", "network_address", "last_good_alerts", "clock",
	"installed_state",
}

// c24aQuickOrder is c24aIDs in spec order. It is the quick-mode list for C24a rows.
var c24aQuickOrder = c24aIDs

// fakeWin implements WinOps. Each method records a call and can be made to panic, block or sleep.
type fakeWin struct {
	mu sync.Mutex

	elevated bool

	svcInfo    winsys.ServiceInfo
	svcInfoErr error
	svcCfg     winsys.ServiceConfig
	svcCfgErr  error

	rights    []string
	rightsErr error

	task    winsys.TaskInfo
	taskErr error

	fw    winsys.FirewallRuleInfo
	fwErr error

	eventSource    bool
	eventSourceErr error

	diskFree int64
	diskErr  error

	acl    map[string]string // path -> icacls text; missing path uses goodACLText
	aclErr error

	owner    map[string]string // path -> owner SID; missing path is Administrators (S-1-5-32-544)
	ownerErr error

	osVersion string
	computer  string
	fqdn      string
	nameErr   error

	ips     []net.IP
	ipErr   error
	dhcp    bool
	dhcpErr error

	delay   time.Duration            // applied to every call
	panicOn string                   // method name that panics
	block   map[string]chan struct{} // method name blocks until the channel is closed

	calls map[string]int
}

func newGoodWin() *fakeWin {
	return &fakeWin{
		elevated: true,
		svcInfo: winsys.ServiceInfo{
			State:     winsys.StateRunning,
			StartType: "automatic",
			Delayed:   true,
			Pid:       4242,
		},
		svcCfg: winsys.ServiceConfig{
			Account:   winsys.ServiceAccount,
			StartType: "automatic",
			Delayed:   true,
			Recovery: []winsys.RecoveryAction{
				{Type: "restart", Delay: 1 * time.Minute},
				{Type: "restart", Delay: 5 * time.Minute},
				{Type: "restart", Delay: 15 * time.Minute},
				{Type: "none"},
			},
			FailureResetPeriod:       24 * time.Hour,
			FailureActionsOnNonCrash: true,
		},
		rights: []string{"SeServiceLogonRight", "SeBackupPrivilege"},
		task: winsys.TaskInfo{
			Exists:         true,
			Enabled:        true,
			User:           "SYSTEM",
			RepeatEvery:    WatchdogEvery,
			BootDelay:      WatchdogBootDelay,
			MultiplePolicy: "IgnoreNew",
		},
		fw: winsys.FirewallRuleInfo{
			Exists:    true,
			Enabled:   true,
			Protocol:  "TCP",
			LocalPort: "8443",
			RemoteIP:  "LocalSubnet",
			Direction: "In",
			Action:    "Allow",
		},
		eventSource: true,
		diskFree:    3 * MinFreeRuntimeBytes,
		acl:         map[string]string{},
		osVersion:   "Windows 11 Home 10.0.26300",
		computer:    "TESTPC",
		fqdn:        "testpc.example.test",
		ips:         []net.IP{net.ParseIP("192.0.2.10")},
		dhcp:        false,
		calls:       map[string]int{},
		block:       map[string]chan struct{}{},
	}
}

// hit records a call and applies the configured panic, block and delay for that method.
func (w *fakeWin) hit(name string) {
	w.mu.Lock()
	w.calls[name]++
	ch := w.block[name]
	doPanic := w.panicOn == name
	delay := w.delay
	w.mu.Unlock()
	if ch != nil {
		<-ch
	}
	if delay > 0 {
		time.Sleep(delay)
	}
	if doPanic {
		panic("fake winsys: " + name + " exploded")
	}
}

func (w *fakeWin) IsElevated() bool {
	w.hit("IsElevated")
	return w.elevated
}

func (w *fakeWin) QueryService(name string) (winsys.ServiceInfo, error) {
	w.hit("QueryService")
	return w.svcInfo, w.svcInfoErr
}

func (w *fakeWin) QueryServiceConfig(name string) (winsys.ServiceConfig, error) {
	w.hit("QueryServiceConfig")
	return w.svcCfg, w.svcCfgErr
}

func (w *fakeWin) AccountRights(account string) ([]string, error) {
	w.hit("AccountRights")
	return append([]string(nil), w.rights...), w.rightsErr
}

func (w *fakeWin) QueryTask(name string) (winsys.TaskInfo, error) {
	w.hit("QueryTask")
	return w.task, w.taskErr
}

func (w *fakeWin) QueryFirewall(name string) (winsys.FirewallRuleInfo, error) {
	w.hit("QueryFirewall")
	return w.fw, w.fwErr
}

func (w *fakeWin) EventSourceRegistered(name string) (bool, error) {
	w.hit("EventSourceRegistered")
	return w.eventSource, w.eventSourceErr
}

func (w *fakeWin) DiskFreeBytes(path string) (int64, error) {
	w.hit("DiskFreeBytes")
	return w.diskFree, w.diskErr
}

func (w *fakeWin) ACLText(path string) (string, error) {
	w.hit("ACLText")
	if w.aclErr != nil {
		return "", w.aclErr
	}
	if txt, ok := w.acl[path]; ok {
		return txt, nil
	}
	return goodACLText, nil
}

func (w *fakeWin) OwnerSID(path string) (string, error) {
	w.hit("OwnerSID")
	if w.ownerErr != nil {
		return "", w.ownerErr
	}
	if sid, ok := w.owner[path]; ok {
		return sid, nil
	}
	return "S-1-5-32-544", nil
}

func (w *fakeWin) OSVersion() string {
	w.hit("OSVersion")
	return w.osVersion
}

func (w *fakeWin) ComputerNames() (string, string, error) {
	w.hit("ComputerNames")
	return w.computer, w.fqdn, w.nameErr
}

func (w *fakeWin) LocalIPv4s() ([]net.IP, error) {
	w.hit("LocalIPv4s")
	return w.ips, w.ipErr
}

func (w *fakeWin) DHCPEnabled(ip net.IP) (bool, error) {
	w.hit("DHCPEnabled")
	return w.dhcp, w.dhcpErr
}

// fixture is one isolated doctor environment: a real temp Root with DB and secrets, and fakes for everything
// else. Tests mutate its fields and then call run.
type fixture struct {
	t   *testing.T
	env *tempenv.Env
	win *fakeWin

	cfg      *config.Config
	problems []config.Problem
	loadErr  error
	secErr   error
	openErr  error
	openReal bool // OpenDB opens a second ModeTool handle instead of returning env.DB
	onOpenDB func()

	rcVer string
	rcErr error

	clock      clockcheck.Result
	clockCalls atomic.Int32
	httpCalls  atomic.Int32
	httpStatus int
	httpErr    error

	cloud *fakeCloud // Deps.Cloud (C24b rows 20-23), see checks_cloud_test.go
	mail  *fakeMail  // Deps.Mail (C24b rows 32-35), see checks_mail_test.go

	timeouts Timeouts
}

// newFixture builds a fully healthy C24a environment. Every local and service row is PASS on it, and the
// DB, secrets, certificate, heartbeat and FY folders are written for real.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	env := tempenv.New(t, tempenv.Options{Now: fixedNow})
	f := &fixture{
		t:          t,
		env:        env,
		win:        newGoodWin(),
		cfg:        goodConfig(env),
		rcVer:      rclone.RcloneVersion,
		clock:      clockcheck.Result{Kind: clockcheck.KindOK, Source: "google"},
		httpStatus: 200,
		cloud:      newGoodCloud(),
		mail:       newGoodMail(),
		timeouts:   Timeouts{PerCheck: 20 * time.Second, Total: 120 * time.Second},
	}
	f.writeGoodFiles()
	f.seedInstalled()
	return f
}

func goodConfig(env *tempenv.Env) *config.Config {
	return &config.Config{
		SchemaVersion: 1,
		FirmName:      "Test Firm",
		Source:        config.Source{Mode: "fy", Path: env.SourceDir},
		Cloud:         config.Cloud{Bucket: "aam-test-bucket", Prefix: "aam/test/"},
		Notifications: config.Notifications{
			SMTPHost:     "smtp.example.test",
			SMTPPort:     587,
			SMTPUsername: "ops@example.test",
			Sender:       "ops@example.test",
			Alerts:       []string{"ops@example.test"},
			Reports:      []string{"reports@example.test"},
		},
		Dashboard: config.Dashboard{Listen: "0.0.0.0:8443"},
	}
}

// secretsPayload mirrors the on-disk secrets.dpapi plaintext (version 1).
type secretsPayload struct {
	Version      int    `json:"version"`
	SMTPPassword string `json:"smtp_password"`
	GCSKeyJSON   string `json:"gcs_key_json"`
	NASPassword  string `json:"nas_password"`
	SessionKey   string `json:"session_key"`
}

// goodGCSKey has the shape ValidateGCSKey accepts. The key material is fake.
const goodGCSKey = `{"type":"service_account","client_email":"aam-test@example-project.iam.gserviceaccount.com",` +
	`"private_key":"-----BEGIN PRIVATE KEY-----\nFAKEFAKEFAKE\n-----END PRIVATE KEY-----\n","project_id":"example-project"}`

func goodPayload() secretsPayload {
	return secretsPayload{
		Version:      1,
		SMTPPassword: "abcdefghijklmnop",
		GCSKeyJSON:   goodGCSKey,
		SessionKey:   base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
}

// writeSecrets writes secrets.dpapi in the tempenv test-cipher format.
func (f *fixture) writeSecrets(pl secretsPayload) {
	f.t.Helper()
	plain, err := json.Marshal(pl)
	must(f.t, err)
	writeFile(f.t, f.env.Paths.Secrets(), secretsCipherPrefix+string(plain), time.Time{})
}

// writeTLS writes a self-signed server.crt and server.key under Root\tls.
func (f *fixture) writeTLS(notAfter time.Time, ips []net.IP, dns []string) {
	f.t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(f.t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "aam-test"},
		NotBefore:    fixedNow.Add(-365 * 24 * time.Hour),
		NotAfter:     notAfter,
		DNSNames:     dns,
		IPAddresses:  ips,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	must(f.t, err)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	writeFile(f.t, f.env.Paths.TLSCert(), string(certPEM), time.Time{})
	keyDER, err := x509.MarshalECPrivateKey(key)
	must(f.t, err)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	writeFile(f.t, f.env.Paths.TLSKey(), string(keyPEM), time.Time{})
}

// writeHeartbeat writes the heartbeat file with the real writer (core/sched), with a time that is age old
// (content and mtime agree).
func (f *fixture) writeHeartbeat(age time.Duration) {
	f.t.Helper()
	at := fixedNow.Add(-age)
	must(f.t, sched.WriteHeartbeat(f.env.Paths, at, 4242, "boot-1"))
	must(f.t, os.Chtimes(f.env.Paths.Heartbeat(), at, at))
}

// writeWatchdogState writes watchdog_state.json with a last_run that is age old.
func (f *fixture) writeWatchdogState(age time.Duration) {
	f.t.Helper()
	body, err := json.Marshal(map[string]string{"last_run": buildinfo.TS(fixedNow.Add(-age))})
	must(f.t, err)
	writeFile(f.t, f.env.Paths.WatchdogState(), string(body), time.Time{})
}

// writeLastGood writes last_good_alerts.json whose written_at is age old.
func (f *fixture) writeLastGood(age time.Duration) {
	f.t.Helper()
	lg := notify.LastGood{
		WrittenAt:         buildinfo.TS(fixedNow.Add(-age)),
		FirmName:          "Test Firm",
		SMTPHost:          "smtp.example.test",
		SMTPPort:          587,
		SMTPUsername:      "ops@example.test",
		Sender:            "ops@example.test",
		Alerts:            []string{"ops@example.test"},
		Reports:           []string{"reports@example.test"},
		SMTPPasswordDPAPI: base64.StdEncoding.EncodeToString([]byte("blob")),
	}
	body, err := json.Marshal(lg)
	must(f.t, err)
	writeFile(f.t, f.env.Paths.LastGoodAlerts(), string(body), time.Time{})
}

// writeGoodFiles lays down every file a healthy box has. Each test then breaks one thing.
func (f *fixture) writeGoodFiles() {
	f.t.Helper()
	p := f.env.Paths

	// config.toml: loadConfig is faked, but the file must exist for the last_good mtime comparison.
	writeFile(f.t, p.Config(), "firm_name = \"Test Firm\"\n", fixedNow.Add(-2*time.Hour))

	f.writeSecrets(goodPayload())

	// rclone binary: the version check is faked, the file must exist for the missing-binary case.
	writeFile(f.t, p.RcloneExe(), "rclone-test-binary", time.Time{})

	f.writeTLS(fixedNow.Add(365*24*time.Hour), []net.IP{net.ParseIP("192.0.2.10")}, []string{"TESTPC", "testpc.example.test"})
	f.writeHeartbeat(1 * time.Minute)
	f.writeWatchdogState(1 * time.Minute)
	f.writeLastGood(1 * time.Hour)

	// A backup younger than 3 days (maint writes one daily).
	writeFile(f.t, p.DBBackup(fixedNow), "backup", fixedNow.Add(-1*time.Hour))

	// FY source folders: the current and the previous FY, both non-empty.
	cur := fy.Of(fixedNow)
	for _, name := range []string{cur.Name(), cur.Prev().Name()} {
		writeFile(f.t, filepath.Join(f.env.SourceDir, name, "statement.txt"), "data", time.Time{})
	}
}

// seedInstalled writes installed_at and the cloud baseline, as setup does.
func (f *fixture) seedInstalled() {
	f.t.Helper()
	ctx := context.Background()
	err := f.env.DB.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetTime(ctx, store.KeyInstalledAt, fixedNow.Add(-30*24*time.Hour)); err != nil {
			return err
		}
		return tx.SetTime(ctx, store.KeyBaselineSince("cloud"), fixedNow.Add(-30*24*time.Hour))
	})
	must(f.t, err)
}

// seedRunStartedAt inserts one run row whose started_at is at (used by the offline clock check).
func (f *fixture) seedRunStartedAt(at time.Time) {
	f.t.Helper()
	ctx := context.Background()
	var id int64
	err := f.env.DB.Write(ctx, func(tx *store.Tx) error {
		var e error
		id, e = tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: "cloud", FY: "FY26-27", PassOrder: 1, Trigger: "scheduled",
			ScheduledFor: at, Status: "QUEUED", AppVersion: "v2",
		})
		return e
	})
	must(f.t, err)
	err = f.env.DB.ExecWriterForTest(ctx, "UPDATE runs SET started_at = ? WHERE id = ?", buildinfo.TS(at), id)
	must(f.t, err)
}

// deps wires every seam to the fixture's mutable fields. NAS stays nil (M3).
func (f *fixture) deps() Deps {
	return Deps{
		Paths: f.env.Paths,
		Now:   f.env.Clock.Now,
		Win:   f.win,
		LoadConfig: func(path string) (*config.Config, []config.Problem, error) {
			return f.cfg, f.problems, f.loadErr
		},
		LoadSecrets: func(path string) (*secrets.Store, error) {
			if f.secErr != nil {
				return nil, f.secErr
			}
			return f.env.Secrets, nil
		},
		OpenDB: func(ctx context.Context) (*store.DB, error) {
			if f.onOpenDB != nil {
				f.onOpenDB()
			}
			if f.openErr != nil {
				return nil, f.openErr
			}
			if f.openReal {
				db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: f.env.Paths.Root, Now: f.env.Clock.Now})
				return db, err
			}
			return f.env.DB, nil
		},
		Cloud: f.cloud,
		Mail:  f.mail,
		Clock: func(ctx context.Context) clockcheck.Result {
			f.clockCalls.Add(1)
			return f.clock
		},
		HTTP: func(ctx context.Context, url string) (int, error) {
			f.httpCalls.Add(1)
			return f.httpStatus, f.httpErr
		},
		RcloneVersion: func(ctx context.Context) (string, error) {
			return f.rcVer, f.rcErr
		},
		Timeouts: f.timeouts,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// run calls Run with a background context.
func (f *fixture) run(quick bool) []Check {
	f.t.Helper()
	return Run(context.Background(), f.deps(), quick)
}

// runCtx calls Run with the given context.
func (f *fixture) runCtx(ctx context.Context, quick bool) []Check {
	f.t.Helper()
	return Run(ctx, f.deps(), quick)
}

// row returns the check with the given id, failing the test when it is absent.
func row(t *testing.T, cs []Check, id string) Check {
	t.Helper()
	for _, c := range cs {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("check %q not in result (%d rows)", id, len(cs))
	return Check{}
}

// wantRow asserts the state of one row and returns it.
func wantRow(t *testing.T, cs []Check, id string, want State) Check {
	t.Helper()
	c := row(t, cs, id)
	if c.State != want {
		t.Fatalf("%s: state = %s, want %s (message %q)", id, c.State, want, c.Message)
	}
	return c
}

// wantContains asserts that the message contains every substring.
func wantContains(t *testing.T, c Check, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if !strings.Contains(c.Message, s) {
			t.Fatalf("%s: message %q does not contain %q", c.ID, c.Message, s)
		}
	}
}

// c24aOnly keeps the rows this chunk owns, in result order.
func c24aOnly(cs []Check) []Check {
	keep := map[string]bool{}
	for _, id := range c24aIDs {
		keep[id] = true
	}
	var out []Check
	for _, c := range cs {
		if keep[c.ID] {
			out = append(out, c)
		}
	}
	return out
}

// snapshotTree lists every file under the given roots with size and mtime. DB sidecars are skipped because a
// read-only SQLite open may touch them.
func snapshotTree(t *testing.T, roots ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			base := filepath.Base(p)
			if strings.HasPrefix(base, "aam.db") {
				return nil
			}
			if d.IsDir() {
				// Folder mtimes move when a temp file is created and removed, so only presence is compared.
				out[p] = "dir"
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			out[p] = fmt.Sprintf("size=%d mtime=%d", info.Size(), info.ModTime().UnixNano())
			return nil
		})
		must(t, err)
	}
	return out
}

// sortedKeys returns the map keys in order, for readable failure output.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// writeFile writes content, creating parent folders, and sets mtime when it is non-zero.
func writeFile(t *testing.T, path, content string, mtime time.Time) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o750))
	must(t, os.WriteFile(path, []byte(content), 0o600))
	if !mtime.IsZero() {
		must(t, os.Chtimes(path, mtime, mtime))
	}
}

// readFile returns the bytes of path, failing the test on error.
func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	return b
}

// must fails the test on a non-nil error.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
}

// errBoom is a generic injected failure.
var errBoom = errors.New("injected failure")

// pathsOf returns the paths value of a fixture, for tests that only need the layout.
func pathsOf(f *fixture) paths.Paths {
	return f.env.Paths
}
