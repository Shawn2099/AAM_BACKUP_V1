package app_test

// ---------------------------------------------------------------------------
// M5-C15 tests: the app wires the dashboard server and starts/stops it with the service.
// IDs: APP-017, APP-018, APP-019 (26 s13), INT-APP-002 (VM only, skipped here).
//
// Sub-cases without a row ID, named by the spec sentence they check:
//   - port busy: 26 s6.2 step 8 "on error: log, retry", 17 s10 "Listen fails"
//   - dashboard up while Running, port released on Stop: 26 s6.2 step 8, s6.7 step 4
//   - not set up: 17 s5.2 (the dashboard still listens and answers 503)
//
// Every listener is 127.0.0.1 on a free port. Each config names that port, so nothing binds
// 0.0.0.0 and nothing leaves the loopback. The TLS client trusts exactly the certificate the
// service wrote to Root\tls, and checks it against the DNS name in that certificate.
//
// These tests use only the public surface of app (Execute, New, SetConfig, Config). The wiring is
// not in app yet, so they fail on their assertions (no dashboard, no cert log, no restart path).
// ---------------------------------------------------------------------------

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/app"
	"aam/internal/config"
	"aam/internal/notify"
	"aam/internal/password"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/winsys"
)

// ---- shared fixtures --------------------------------------------------------

// wwEventLog is the Event Log seam. The service goroutine and the test both touch it, so it locks.
type wwEventLog struct {
	mu  sync.Mutex
	ids []int
}

func (l *wwEventLog) add(id int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ids = append(l.ids, id)
}

func (l *wwEventLog) Info(id int, _ string) error    { l.add(id); return nil }
func (l *wwEventLog) Warning(id int, _ string) error { l.add(id); return nil }
func (l *wwEventLog) Error(id int, _ string) error   { l.add(id); return nil }

func (l *wwEventLog) has(id int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, v := range l.ids {
		if v == id {
			return true
		}
	}
	return false
}

// wwPaths returns a fresh Root and Bin under a temp dir, with the folders the service expects.
func wwPaths(t *testing.T) paths.Paths {
	t.Helper()
	base := t.TempDir()
	p := paths.New(filepath.Join(base, "root"), filepath.Join(base, "bin"))
	if err := p.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	if err := os.MkdirAll(p.Bin, 0o750); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	return p
}

// wwFreeAddr returns a loopback address whose port was free a moment ago.
func wwFreeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// wwWriteConfig writes a valid config that listens on listen (loopback only).
func wwWriteConfig(t *testing.T, p paths.Paths, listen string) {
	t.Helper()
	src := filepath.Join(filepath.Dir(p.Root), "src")
	if err := os.MkdirAll(src, 0o750); err != nil {
		t.Fatal(err)
	}
	toml := validTOML(src) + "\n[dashboard]\nlisten = " + strconv.Quote(listen) + "\n"
	if err := os.WriteFile(p.Config(), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
}

// wwCreateDB creates aam.db (ModeService needs it to exist) and writes settings into it.
func wwCreateDB(t *testing.T, p paths.Paths, settings map[string]string) {
	t.Helper()
	db, _, err := store.Open(t.Context(), store.OpenOptions{Mode: store.ModeCreate, Root: p.Root})
	if err != nil {
		t.Fatalf("store.Open(create): %v", err)
	}
	for k, v := range settings {
		if err := db.SetSetting(t.Context(), k, v); err != nil {
			t.Fatalf("SetSetting(%s): %v", k, err)
		}
	}
	_ = db.Close()
}

// wwCreateSecrets writes secrets.dpapi with a fresh session key, the way aam install does.
func wwCreateSecrets(t *testing.T, p paths.Paths) {
	t.Helper()
	if err := secrets.Open(p.Secrets(), winsys.DPAPI{}).Create(); err != nil {
		t.Fatalf("secrets.Create: %v", err)
	}
}

// wwHash is a real Argon2id PHC string for pw.
func wwHash(t *testing.T, pw string) string {
	t.Helper()
	h, err := password.Hash(pw, rand.Reader)
	if err != nil {
		t.Fatalf("password.Hash: %v", err)
	}
	return h
}

// wwService is one running (or starting) Execute call.
type wwService struct {
	t    *testing.T
	r    chan winsys.ChangeRequest
	s    chan winsys.Status
	el   *wwEventLog
	done chan wwExit
}

type wwExit struct {
	svc  bool
	code uint32
}

// wwStart runs app.Execute in a goroutine with SkipChdir and a fake Event Log. A cleanup sends
// Stop in case the test failed before stopping the service.
func wwStart(t *testing.T, p paths.Paths) *wwService {
	t.Helper()
	w := &wwService{
		t:    t,
		r:    make(chan winsys.ChangeRequest, 8),
		s:    make(chan winsys.Status, 256),
		el:   &wwEventLog{},
		done: make(chan wwExit, 1),
	}
	go func() {
		svc, code := app.Execute(app.Options{Paths: p, EventLog: w.el, SkipChdir: true}, nil, w.r, w.s)
		w.done <- wwExit{svc: svc, code: code}
	}()
	t.Cleanup(func() {
		select {
		case w.r <- winsys.ChangeRequest{Cmd: winsys.CmdStop}:
		default:
		}
	})
	return w
}

// waitRunning waits for StateRunning. A Stopped status before that is a failure.
func (w *wwService) waitRunning() {
	w.t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case st := <-w.s:
			if st.State == winsys.StateRunning {
				return
			}
			if st.State == winsys.StateStopped {
				w.t.Fatalf("service stopped before Running: %+v (Event Log %v)", st, w.el.ids)
			}
		case <-deadline:
			w.t.Fatalf("service did not reach Running within 30 s")
		}
	}
}

// waitExit waits for Execute to return and gives its result.
func (w *wwService) waitExit() wwExit {
	w.t.Helper()
	select {
	case e := <-w.done:
		return e
	case <-time.After(30 * time.Second):
		w.t.Fatalf("service did not exit within 30 s")
		return wwExit{}
	}
}

// stop sends the admin Stop and waits for the exit (budget: 26 s6.7, well inside 30 s).
func (w *wwService) stop() wwExit {
	w.t.Helper()
	w.r <- winsys.ChangeRequest{Cmd: winsys.CmdStop}
	return w.waitExit()
}

// wwWaitDialable waits until addr accepts a TCP connection (the dashboard listening).
func wwWaitDialable(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("dashboard is not listening on %s within 10 s", addr)
}

// wwClient trusts the certificate the service wrote to Root\tls and checks it against the DNS
// name inside that certificate. The connection itself goes to the loopback address.
func wwClient(t *testing.T, p paths.Paths) *http.Client {
	t.Helper()
	data, err := os.ReadFile(p.TLSCert())
	if err != nil {
		t.Fatalf("read service certificate %s: %v", p.TLSCert(), err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatalf("service certificate %s is not PEM", p.TLSCert())
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse service certificate: %v", err)
	}
	if len(leaf.DNSNames) == 0 {
		t.Fatalf("service certificate has no DNS name")
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    pool,
			ServerName: leaf.DNSNames[0],
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// wwReply is what the tests need from an answer.
type wwReply struct {
	code    int
	body    string
	cookies []*http.Cookie
}

// wwPost sends a form POST. The Origin header is the dashboard's own origin, as a browser on the
// same page sends it, so CrossOriginProtection lets it through.
func wwPost(t *testing.T, client *http.Client, u string, form url.Values, cookie *http.Cookie) wwReply {
	t.Helper()
	parsed, err := url.Parse(u)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://"+parsed.Host)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", u, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return wwReply{code: resp.StatusCode, body: string(body), cookies: resp.Cookies()}
}

// wwLogLines returns every line of every log file under Root\logs.
func wwLogLines(t *testing.T, p paths.Paths) []string {
	t.Helper()
	entries, err := os.ReadDir(p.LogsDir())
	if err != nil {
		return nil
	}
	var lines []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(p.LogsDir(), e.Name()))
		if err != nil {
			continue
		}
		lines = append(lines, strings.Split(string(data), "\n")...)
	}
	return lines
}

// wwHasLogLine reports whether a log line at level has every needle (case-insensitive).
func wwHasLogLine(lines []string, level string, needles ...string) bool {
	for _, ln := range lines {
		l := strings.ToLower(ln)
		if !strings.Contains(ln, `"level":"`+level+`"`) {
			continue
		}
		ok := true
		for _, n := range needles {
			if !strings.Contains(l, strings.ToLower(n)) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// ---- APP-017 ----------------------------------------------------------------

// APP-017 (26 s13): a restart request stops the service with code 9. The request is the real
// one: an admin login, then POST /settings/restart (17 s6.11), which calls app.RequestRestart.
func TestAPP017_RestartRequestStopsWithCode9(t *testing.T) {
	// The restart is pressed seconds after the start; the just-started guard (R1) is checked in TestAPP017b.
	app.DisableRestartGuard(t)
	p := wwPaths(t)
	addr := wwFreeAddr(t)
	wwWriteConfig(t, p, addr)
	const adminPW = "Admin-Pass-4417"
	wwCreateDB(t, p, map[string]string{
		store.KeyAdminHash:  wwHash(t, adminPW),
		store.KeyViewerHash: wwHash(t, "Viewer-Pass-9034"),
	})
	wwCreateSecrets(t, p)

	svc := wwStart(t, p)
	svc.waitRunning()
	wwWaitDialable(t, addr)
	client := wwClient(t, p)
	base := "https://" + addr

	login := wwPost(t, client, base+"/login", url.Values{"name": {"Admin"}, "password": {adminPW}, "next": {"/status"}}, nil)
	if login.code != http.StatusSeeOther {
		t.Fatalf("admin login: status %d, want 303", login.code)
	}
	var session *http.Cookie
	for _, c := range login.cookies {
		if c.Name == "aam_s" {
			session = c
		}
	}
	if session == nil {
		t.Fatalf("admin login set no aam_s cookie")
	}

	restart := wwPost(t, client, base+"/settings/restart", url.Values{}, session)
	if restart.code != http.StatusSeeOther {
		t.Fatalf("POST /settings/restart: status %d, want 303 to the restarting page (R1)", restart.code)
	}

	exit := svc.waitExit()
	if !exit.svc || exit.code != 9 {
		t.Fatalf("exit = %+v, want service-specific code 9 (RestartExitCode)", exit)
	}
	if !svc.el.has(101) {
		t.Errorf("Event Log 101 (service stopped) not written: %v", svc.el.ids)
	}
}

// TestAPP017b_RestartRightAfterStartRefused (R1, fix-batch-203): the real app passes its uptime to the dashboard, so
// a restart POST in the first 2 minutes after the start (a resent form after a restart) answers "Restarted just
// now; nothing to do." and the service keeps running.
func TestAPP017b_RestartRightAfterStartRefused(t *testing.T) {
	p := wwPaths(t)
	addr := wwFreeAddr(t)
	wwWriteConfig(t, p, addr)
	const adminPW = "Admin-Pass-4417"
	wwCreateDB(t, p, map[string]string{
		store.KeyAdminHash:  wwHash(t, adminPW),
		store.KeyViewerHash: wwHash(t, "Viewer-Pass-9034"),
	})
	wwCreateSecrets(t, p)

	svc := wwStart(t, p)
	svc.waitRunning()
	wwWaitDialable(t, addr)
	client := wwClient(t, p)
	base := "https://" + addr

	login := wwPost(t, client, base+"/login", url.Values{"name": {"Admin"}, "password": {adminPW}, "next": {"/status"}}, nil)
	var session *http.Cookie
	for _, c := range login.cookies {
		if c.Name == "aam_s" {
			session = c
		}
	}
	if session == nil {
		t.Fatalf("admin login set no aam_s cookie (status %d)", login.code)
	}

	restart := wwPost(t, client, base+"/settings/restart", url.Values{}, session)
	if restart.code != http.StatusConflict || !strings.Contains(restart.body, "AAM Backup started less than 2 minutes ago. If you saved a setting since then, wait 2 minutes.") {
		t.Fatalf("POST /settings/restart right after the start: status %d, want 409 \"Restarted just now\" (body %q)",
			restart.code, restart.body)
	}
	select {
	case e := <-svc.done:
		t.Fatalf("service exited (%+v) after a refused restart", e)
	case <-time.After(3 * time.Second):
	}
}

// ---- APP-018 ----------------------------------------------------------------

// APP-018 (26 s13): a certificate failure leaves the service Running with no dashboard, and the
// backups go on. The failure is real: Root\tls is a file, so the cert cannot be written
// (17 s6.2 step 3d). The backups going on are shown by the scheduler's heartbeat (08 s3.1: the
// heartbeat is written at each tick, the first one right after start).
func TestAPP018_CertFailureRunsWithoutDashboard(t *testing.T) {
	p := wwPaths(t)
	addr := wwFreeAddr(t)
	wwWriteConfig(t, p, addr)
	wwCreateDB(t, p, nil)
	wwCreateSecrets(t, p)
	if err := os.RemoveAll(p.TLSDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.TLSDir(), []byte("a file where the tls folder belongs"), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := wwStart(t, p)
	svc.waitRunning()

	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(p.Heartbeat()); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no heartbeat within 10 s: the scheduler is not running")
		}
		time.Sleep(50 * time.Millisecond)
	}

	if conn, err := net.DialTimeout("tcp", addr, 300*time.Millisecond); err == nil {
		_ = conn.Close()
		t.Errorf("dashboard listens on %s although the certificate could not be made", addr)
	}
	if !wwHasLogLine(wwLogLines(t, p), "ERROR", "tls_cert") {
		t.Errorf("no ERROR tls_cert line in the service log (26 s6.2 step 8)")
	}

	exit := svc.stop()
	if exit.svc || exit.code != 0 {
		t.Errorf("stop after a cert failure: exit %+v, want false, 0", exit)
	}
}

// ---- APP-019 ----------------------------------------------------------------

// APP-019 (26 s13, s6.6): SetConfig swaps the live config and rewrites last_good_alerts.json.
// Config() returns the new pointer, and the file carries the new firm name and alerts.
func TestAPP019_SetConfigReplacesLiveConfigAndRewritesLastGood(t *testing.T) {
	p := wwPaths(t)
	src := filepath.Join(filepath.Dir(p.Root), "src")
	if err := os.MkdirAll(src, 0o750); err != nil {
		t.Fatal(err)
	}
	wwCreateDB(t, p, nil)
	db, _, err := store.Open(t.Context(), store.OpenOptions{Mode: store.ModeService, Root: p.Root})
	if err != nil {
		t.Fatalf("store.Open(service): %v", err)
	}
	defer func() { _ = db.Close() }()

	cfg1 := config.Default()
	cfg1.Source.Mode = "whole_drive"
	cfg1.Source.Path = src
	cfg1.Cloud.Bucket = "b"
	cfg1.FirmName = "Before Firm"
	cfg1.Notifications.Alerts = []string{"before@example.test"}

	a, err := app.New(p, &cfg1, nil, nil, db, time.Now, &wwEventLog{})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	if a.Config() != &cfg1 {
		t.Fatalf("Config() before SetConfig is not the composed config")
	}

	cfg2 := cfg1
	cfg2.FirmName = "After Firm"
	cfg2.Notifications.Alerts = []string{"after@example.test"}
	a.SetConfig(&cfg2)

	if a.Config() != &cfg2 {
		t.Fatalf("Config() after SetConfig is not the new config")
	}
	raw, err := os.ReadFile(p.LastGoodAlerts())
	if err != nil {
		t.Fatalf("last_good_alerts.json not written: %v", err)
	}
	var lg notify.LastGood
	if err := json.Unmarshal(raw, &lg); err != nil {
		t.Fatalf("last_good_alerts.json does not parse: %v", err)
	}
	if lg.FirmName != "After Firm" {
		t.Errorf("last_good firm_name = %q, want the new value", lg.FirmName)
	}
	if len(lg.Alerts) != 1 || lg.Alerts[0] != "after@example.test" {
		t.Errorf("last_good alerts = %v, want [after@example.test]", lg.Alerts)
	}
}

// ---- sub-cases (no row ID) --------------------------------------------------

// Dashboard busy port (26 s6.2 step 8: a Serve error is logged and retried; 17 s10 "Listen fails"):
// the service still reports Running, logs the failure, and answers a Stop normally. The retry
// after one TickInterval (60 s) is not run here: there is no seam for the interval.
func TestAPP_DashboardPortBusyKeepsServiceRunning(t *testing.T) {
	hold, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("hold port: %v", err)
	}
	defer func() { _ = hold.Close() }()
	p := wwPaths(t)
	wwWriteConfig(t, p, hold.Addr().String())
	wwCreateDB(t, p, nil)
	wwCreateSecrets(t, p)

	svc := wwStart(t, p)
	svc.waitRunning()

	exit := svc.stop()
	if exit.svc || exit.code != 0 {
		t.Errorf("stop with a busy dashboard port: exit %+v, want false, 0", exit)
	}
	if !wwHasLogLine(wwLogLines(t, p), "ERROR", "dashboard") && !wwHasLogLine(wwLogLines(t, p), "WARN", "dashboard") &&
		!wwHasLogLine(wwLogLines(t, p), "ERROR", "listen") && !wwHasLogLine(wwLogLines(t, p), "WARN", "listen") {
		t.Errorf("no ERROR or WARN log line about the dashboard listen failure")
	}
}

// Dashboard up while Running and gone after Stop (26 s6.2 step 8, s6.7 step 4): /health answers
// over TLS, and the port is free again once the service has exited.
func TestAPP_DashboardServesWhileRunningAndReleasesPortOnStop(t *testing.T) {
	p := wwPaths(t)
	addr := wwFreeAddr(t)
	wwWriteConfig(t, p, addr)
	wwCreateDB(t, p, nil)
	wwCreateSecrets(t, p)

	svc := wwStart(t, p)
	svc.waitRunning()
	wwWaitDialable(t, addr)

	resp, err := wwClient(t, p).Get("https://" + addr + "/health")
	if err != nil {
		t.Fatalf("HTTPS GET /health while Running: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), `"service":"ok"`) {
		t.Errorf("GET /health: status %d body %q, want the service ok body", resp.StatusCode, body)
	}

	exit := svc.stop()
	if exit.svc || exit.code != 0 {
		t.Fatalf("stop: exit %+v, want false, 0", exit)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("dashboard port %s still held after Stop: %v", addr, err)
	}
	_ = ln.Close()
}

// Not set up (17 s5.2): with no admin password the dashboard still listens and every page except
// /health and the stylesheet answers 503 with the not-set-up notice.
func TestAPP_NotSetUpDashboardAnswers503(t *testing.T) {
	p := wwPaths(t)
	addr := wwFreeAddr(t)
	wwWriteConfig(t, p, addr)
	wwCreateDB(t, p, nil)
	wwCreateSecrets(t, p)

	svc := wwStart(t, p)
	svc.waitRunning()
	wwWaitDialable(t, addr)

	resp, err := wwClient(t, p).Get("https://" + addr + "/status")
	if err != nil {
		t.Fatalf("HTTPS GET /status: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(strings.ToLower(string(body)), "no admin password yet") {
		t.Errorf("GET /status before set-password: status %d, want 503 with the not-set-up notice", resp.StatusCode)
	}
	if exit := svc.stop(); exit.svc || exit.code != 0 {
		t.Errorf("stop: exit %+v, want false, 0", exit)
	}
}

// ---- INT-APP-002 (VM only) --------------------------------------------------

// INT-APP-002 (26 s13): a restart request (exit 9) comes back through the SCM failure actions, and
// the service is Running again within 2 minutes. It needs the installed service on a VM, the
// dashboard reachable, and the admin password. It is skipped everywhere else.
//
// Environment: AAM_INT_SCM=1, AAM_INT_ADMIN_PASSWORD, AAM_INT_DASHBOARD (host:port, default
// 127.0.0.1:8443). The test logs in over TLS with the service's own certificate from paths.Resolve.
func TestINTAPP002_RestartViaFailureActions(t *testing.T) {
	if os.Getenv("AAM_INT_SCM") != "1" {
		t.Skip("VM only: set AAM_INT_SCM=1 on a VM with the AamBackup service (winsys.ServiceName) installed, plus AAM_INT_ADMIN_PASSWORD")
	}
	pw := os.Getenv("AAM_INT_ADMIN_PASSWORD")
	if pw == "" {
		t.Fatal("AAM_INT_SCM=1 needs AAM_INT_ADMIN_PASSWORD")
	}
	dash := os.Getenv("AAM_INT_DASHBOARD")
	if dash == "" {
		dash = "127.0.0.1:8443"
	}
	p, err := paths.Resolve()
	if err != nil {
		t.Fatalf("paths.Resolve: %v", err)
	}

	_, pidBefore := wwSCState(t)
	client := wwClient(t, p)
	base := "https://" + dash
	login := wwPost(t, client, base+"/login", url.Values{"name": {"Admin"}, "password": {pw}, "next": {"/status"}}, nil)
	if login.code != http.StatusSeeOther {
		t.Fatalf("admin login on the VM: status %d, want 303", login.code)
	}
	var session *http.Cookie
	for _, c := range login.cookies {
		if c.Name == "aam_s" {
			session = c
		}
	}
	if session == nil {
		t.Fatal("admin login on the VM set no aam_s cookie")
	}
	if r := wwPost(t, client, base+"/settings/restart", url.Values{}, session); r.code != http.StatusSeeOther {
		t.Fatalf("POST /settings/restart on the VM: status %d, want 303 (R1; 409 means the service started under 2 minutes ago)", r.code)
	}

	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		state, pid := wwSCState(t)
		if state == "RUNNING" && pid != "" && pid != pidBefore {
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatalf("%s not Running with a new PID within 2 minutes of the restart request", winsys.ServiceName)
}

// wwSCState reads the service state name (RUNNING, STOPPED, ...) and PID from sc.exe (VM only).
// The lines look like "        STATE              : 4  RUNNING" and "        PID                : 1234".
func wwSCState(t *testing.T) (state, pid string) {
	t.Helper()
	out, err := exec.Command("sc.exe", "queryex", winsys.ServiceName).CombinedOutput()
	if err != nil {
		t.Fatalf("sc.exe queryex: %v: %s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[1] != ":" {
			continue
		}
		switch fields[0] {
		case "STATE":
			state = fields[len(fields)-1]
		case "PID":
			pid = fields[len(fields)-1]
		}
	}
	return state, pid
}
