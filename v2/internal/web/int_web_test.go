package web

// ---------------------------------------------------------------------------
// M5-C17 integration tests: a real TLS server and a real login flow (M5 row C17).
//
// Spec naming: M5.md C17 names INT-WEB-001 and INT-WEB-002 as "real TLS server + real login flow",
// which is what these tests cover. 02_MODULE_SPECS/17_web.md s13.4 defines the two rows differently
// (INT-WEB-001 = Windows key ACL on a VM, INT-WEB-002 = manual browser exception memory, SPK-15).
// The mismatch is reported, not resolved here. No row ID in 17_web.md is covered by the ACL or the
// browser checks in this file.
//
// Nothing is faked. The certificate comes from EnsureCert (the production entry point, so the real
// winsys.SetKeyACL seam runs). The server is New (the production route table and middleware chain)
// run by Serve on a loopback socket. The password hashes are password.Hash with crypto/rand. The
// client is net/http with a cookie jar and real TLS verification against the certificate that
// Serve presents. Requests carry the Origin and Sec-Fetch-Site headers a same-origin browser form sends.
//
// Shared-file note: this file defines only int-prefixed helpers, so it does not depend on the
// helpers of the other test files in the package.
// ---------------------------------------------------------------------------

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/password"
	"aam/internal/testsupport/tempenv"
)

// ---- fixtures ---------------------------------------------------------------

const (
	intWebAdminPW  = "int web admin passphrase"
	intWebViewerPW = "int web viewer passphrase"
	intWebWrongPW  = "int web wrong passphrase"
)

// intWebHashes holds the two PHC strings. Argon2id (m=64 MiB) runs twice per test binary.
var intWebHashes struct {
	once          sync.Once
	admin, viewer string
	err           error
}

func intWebPHCs(t *testing.T) (admin, viewer string) {
	t.Helper()
	intWebHashes.once.Do(func() {
		intWebHashes.admin, intWebHashes.err = password.Hash(intWebAdminPW, rand.Reader)
		if intWebHashes.err != nil {
			return
		}
		intWebHashes.viewer, intWebHashes.err = password.Hash(intWebViewerPW, rand.Reader)
	})
	if intWebHashes.err != nil {
		t.Fatalf("password.Hash: %v", intWebHashes.err)
	}
	return intWebHashes.admin, intWebHashes.viewer
}

// intWebFreeAddr returns a loopback address whose port was free a moment ago.
func intWebFreeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// intWebServer is a running production server on a loopback TLS port.
type intWebServer struct {
	base string          // https://127.0.0.1:<port>
	cert tls.Certificate // the certificate Serve presents (from EnsureCert)
	env  *tempenv.Env    // real SQLite store and secrets file (tempenv)
}

// intWebStart builds the production server (New) over a real SQLite store, a real secrets file with
// a session key, both password hashes in settings, and a certificate from EnsureCert. Serve runs in
// a goroutine on a free loopback port. Cleanup cancels Serve and waits for it to return.
func intWebStart(t *testing.T) *intWebServer {
	t.Helper()
	adminHash, viewerHash := intWebPHCs(t)

	env := tempenv.New(t, tempenv.Options{Now: time.Now()})
	if err := env.Secrets.Create(); err != nil {
		t.Fatalf("secrets.Create: %v", err)
	}
	ctx := context.Background()
	if err := env.DB.SetSetting(ctx, "admin_hash", adminHash); err != nil {
		t.Fatalf("SetSetting admin_hash: %v", err)
	}
	if err := env.DB.SetSetting(ctx, "viewer_hash", viewerHash); err != nil {
		t.Fatalf("SetSetting viewer_hash: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cert, err := EnsureCert(env.Paths, time.Now(), intWebNames(), logger)
	if err != nil {
		t.Fatalf("EnsureCert: %v", err)
	}

	addr := intWebFreeAddr(t)
	cfg := config.Default()
	cfg.Dashboard.Listen = addr
	srv, err := New(ServerDeps{
		Paths:   env.Paths,
		Store:   env.DB,
		Config:  func() *config.Config { return &cfg },
		Secrets: env.Secrets,
		Restart: func() error { return nil },
		Now:     time.Now,
		Log:     logger,
		Rand:    rand.Reader,
	})
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}

	runCtx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(runCtx, cert) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-errCh:
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				t.Errorf("Serve returned %v after cancel, want nil or http.ErrServerClosed", err)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("Serve did not return within 10 s after cancel")
		}
	})
	intWebWaitListening(t, addr, errCh)

	return &intWebServer{base: "https://" + addr, cert: cert, env: env}
}

// intWebNames are the certificate names: the DNS name and the loopback IP the client connects to, so
// the client verifies the IP SAN, not a name override.
func intWebNames() CertNames {
	return CertNames{Computer: "AAM-INT-TEST", IPv4: []net.IP{net.ParseIP("127.0.0.1")}}
}

// intWebWaitListening waits until addr accepts TCP. It fails at once if Serve has already returned.
func intWebWaitListening(t *testing.T, addr string, errCh <-chan error) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-errCh:
			t.Fatalf("Serve returned before listening on %s: %v", addr, err)
		default:
		}
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("Serve did not listen on %s within 5 s", addr)
}

// client returns a browser-like client: a cookie jar, no redirect following, and TLS verification
// against the server's own certificate only.
func (s *intWebServer) client(t *testing.T) *http.Client {
	t.Helper()
	return s.clientTrusting(t, s.cert)
}

// clientTrusting returns a client whose only trust anchor is the leaf of trusted.
func (s *intWebServer) clientTrusting(t *testing.T, trusted tls.Certificate) *http.Client {
	t.Helper()
	leaf, err := x509.ParseCertificate(trusted.Certificate[0])
	if err != nil {
		t.Fatalf("parse trusted leaf: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar: %v", err)
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS12,
	}}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{
		Jar:       jar,
		Transport: tr,
		Timeout:   15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// intWebResp is one response, read in full.
type intWebResp struct {
	Code   int
	Header http.Header
	Body   string
	TLS    *tls.ConnectionState
}

// do sends one request over TLS and reads the whole response. A nil form sends no body.
func (s *intWebServer) do(t *testing.T, c *http.Client, method, path string, form url.Values, hdr map[string]string) intWebResp {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, s.base+path, body)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, path, err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s over TLS: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s body: %v", method, path, err)
	}
	return intWebResp{Code: resp.StatusCode, Header: resp.Header, Body: string(b), TLS: resp.TLS}
}

// sameOrigin are the headers a browser sends on a same-origin form POST.
func (s *intWebServer) sameOrigin() map[string]string {
	return map[string]string{"Origin": s.base, "Sec-Fetch-Site": "same-origin"}
}

// post is a same-origin form POST (or a bodyless POST when form is nil).
func (s *intWebServer) post(t *testing.T, c *http.Client, path string, form url.Values) intWebResp {
	t.Helper()
	return s.do(t, c, http.MethodPost, path, form, s.sameOrigin())
}

// get is a GET with no extra headers.
func (s *intWebServer) get(t *testing.T, c *http.Client, path string) intWebResp {
	t.Helper()
	return s.do(t, c, http.MethodGet, path, nil, nil)
}

// login POSTs the password to /login and returns the response (no assertion on the outcome).
func (s *intWebServer) login(t *testing.T, c *http.Client, pw, next string) intWebResp {
	t.Helper()
	return s.post(t, c, "/login", url.Values{"password": {pw}, "next": {next}})
}

// loginOK logs in with pw and fails the test unless the server answers 303 to /status with a cookie.
func (s *intWebServer) loginOK(t *testing.T, c *http.Client, pw string) intWebResp {
	t.Helper()
	r := s.login(t, c, pw, "/status")
	if r.Code != http.StatusSeeOther {
		t.Fatalf("login: status %d, want 303 (body %q)", r.Code, r.Body)
	}
	if got := r.Header.Get("Location"); got != "/status" {
		t.Fatalf("login: Location %q, want /status", got)
	}
	if intWebSetCookie(r) == "" {
		t.Fatalf("login: no aam_s cookie set")
	}
	return r
}

// intWebSetCookie returns the aam_s Set-Cookie line of r, or "" when r sets none.
func intWebSetCookie(r intWebResp) string {
	for _, v := range r.Header.Values("Set-Cookie") {
		if strings.HasPrefix(v, "aam_s=") {
			return v
		}
	}
	return ""
}

// intWebExpectRedirect fails unless r is a 303 to location.
func intWebExpectRedirect(t *testing.T, what string, r intWebResp, location string) {
	t.Helper()
	if r.Code != http.StatusSeeOther {
		t.Errorf("%s: status %d, want 303", what, r.Code)
	}
	if got := r.Header.Get("Location"); got != location {
		t.Errorf("%s: Location %q, want %q", what, got, location)
	}
}

// ---- INT-WEB-001: real TLS server and real login flow -----------------------

// The certificate Serve presents is the one EnsureCert produced, the TLS session is TLS 1.2 or later,
// and the response carries the security headers of 17 s6.3 step 2 (no HSTS, H13).
func TestINT_WEB001_TLSServerPresentsCertFromEnsureCert(t *testing.T) {
	s := intWebStart(t)
	c := s.client(t)

	r := s.get(t, c, "/login")
	if r.Code != http.StatusOK {
		t.Fatalf("GET /login: status %d, want 200", r.Code)
	}
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		t.Fatalf("GET /login: no TLS state on the response")
	}
	if r.TLS.Version < tls.VersionTLS12 {
		t.Errorf("TLS version 0x%x, want TLS 1.2 or later", r.TLS.Version)
	}
	if got := r.TLS.PeerCertificates[0].Raw; string(got) != string(s.cert.Certificate[0]) {
		t.Errorf("server presented a different certificate than the one EnsureCert returned")
	}
	if r.Header.Get("Content-Security-Policy") == "" {
		t.Errorf("Content-Security-Policy header missing")
	}
	if got := r.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q on a page, want no-store", got)
	}
	if r.Header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("X-Frame-Options %q, want DENY", r.Header.Get("X-Frame-Options"))
	}
	if got := r.Header.Get("Strict-Transport-Security"); got != "" {
		t.Errorf("Strict-Transport-Security %q, want none (H13)", got)
	}
}

// Full login flow over TLS: the login form renders, a correct admin password gets a 303 with the
// session cookie, the cookie carries the session to the protected pages (/ and /status), and the
// admin-only /settings page opens for the fresh admin session.
func TestINT_WEB001_LoginThenProtectedPage(t *testing.T) {
	s := intWebStart(t)
	c := s.client(t)

	form := s.get(t, c, "/login")
	if form.Code != http.StatusOK || !strings.Contains(form.Body, `name="password"`) {
		t.Fatalf("GET /login: status %d, password field present %v", form.Code, strings.Contains(form.Body, `name="password"`))
	}

	s.loginOK(t, c, intWebAdminPW)

	u, err := url.Parse(s.base)
	if err != nil {
		t.Fatalf("parse base: %v", err)
	}
	if len(c.Jar.Cookies(u)) == 0 {
		t.Fatalf("cookie jar holds no cookie for the server after login")
	}

	root := s.get(t, c, "/")
	intWebExpectRedirect(t, "GET / with session", root, "/status")

	status := s.get(t, c, "/status")
	if status.Code != http.StatusOK {
		t.Fatalf("GET /status with session: status %d, want 200 (body head %q)", status.Code, intWebHead(status.Body))
	}
	if !strings.Contains(strings.ToLower(status.Body), "<html") {
		t.Errorf("GET /status: body is not an HTML page")
	}
	if ct := status.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("GET /status Content-Type %q, want text/html", ct)
	}

	settings := s.get(t, c, "/settings")
	if settings.Code != http.StatusOK {
		t.Errorf("GET /settings with fresh admin session: status %d, want 200", settings.Code)
	}
}

// Without a session every protected page sends the browser to /login with the page as next, and a
// POST goes back to /status (17 s5.1 "none"). The login page itself stays reachable.
func TestINT_WEB001_UnauthenticatedRedirectsToLogin(t *testing.T) {
	s := intWebStart(t)
	c := s.client(t) // empty jar

	intWebExpectRedirect(t, "GET /status", s.get(t, c, "/status"), "/login?next=%2Fstatus")
	intWebExpectRedirect(t, "GET /", s.get(t, c, "/"), "/login?next=%2F")
	intWebExpectRedirect(t, "GET /settings", s.get(t, c, "/settings"), "/login?next=%2Fsettings")
	intWebExpectRedirect(t, "POST /settings", s.post(t, c, "/settings", url.Values{}), "/login?next=/status")

	if r := s.get(t, c, "/login"); r.Code != http.StatusOK {
		t.Errorf("GET /login without session: status %d, want 200", r.Code)
	}
}

// A wrong password is refused with 401 and the same message every time; no cookie is set, the
// protected page still redirects to login afterwards, and an empty password is a 400 before any hash
// check.
func TestINT_WEB001_WrongPasswordRejected(t *testing.T) {
	s := intWebStart(t)
	c := s.client(t)

	bad := s.login(t, c, intWebWrongPW, "/status")
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("POST /login wrong password: status %d, want 401", bad.Code)
	}
	if !strings.Contains(bad.Body, "Wrong password.") {
		t.Errorf("POST /login wrong password: body does not carry the refusal text")
	}
	if got := intWebSetCookie(bad); got != "" {
		t.Errorf("POST /login wrong password set a session cookie: %q", got)
	}

	empty := s.login(t, c, "", "/status")
	if empty.Code != http.StatusBadRequest {
		t.Errorf("POST /login empty password: status %d, want 400", empty.Code)
	}

	intWebExpectRedirect(t, "GET /status after refused logins", s.get(t, c, "/status"), "/login?next=%2Fstatus")
}

// The viewer password gives a viewer session: the status page opens, the admin page is refused with
// 403 and the admin notice, and the session cookie is the viewer role's cookie (no admin_unix).
func TestINT_WEB001_ViewerPasswordGetsViewerRole(t *testing.T) {
	s := intWebStart(t)
	c := s.client(t)

	s.loginOK(t, c, intWebViewerPW)

	if st := s.get(t, c, "/status"); st.Code != http.StatusOK {
		t.Errorf("GET /status with viewer session: status %d, want 200", st.Code)
	}
	adm := s.get(t, c, "/settings")
	if adm.Code != http.StatusForbidden {
		t.Errorf("GET /settings with viewer session: status %d, want 403", adm.Code)
	}
	if !strings.Contains(adm.Body, "You need the admin password") {
		t.Errorf("GET /settings with viewer session: body lacks the admin notice")
	}
}

// Logout clears the browser cookie (Max-Age=0) and sends the user to /login; the next protected
// request is refused like an anonymous one.
func TestINT_WEB001_LogoutEndsBrowserSession(t *testing.T) {
	s := intWebStart(t)
	c := s.client(t)

	s.loginOK(t, c, intWebAdminPW)

	out := s.post(t, c, "/logout", nil)
	intWebExpectRedirect(t, "POST /logout", out, "/login")
	cleared := intWebSetCookie(out)
	if cleared == "" {
		t.Fatalf("POST /logout set no aam_s cookie, want a cleared one")
	}
	if !strings.Contains(cleared, "Max-Age=0") {
		t.Errorf("logout cookie %q, want Max-Age=0", cleared)
	}

	intWebExpectRedirect(t, "GET /status after logout", s.get(t, c, "/status"), "/login?next=%2Fstatus")
}

// GET /health is public and answers from the heartbeat file and the database. Without a heartbeat it
// is 503; with a fresh heartbeat it is 200 with the JSON body of 17 s6.14, over TLS and without a
// session.
func TestINT_WEB001_HealthOverTLS(t *testing.T) {
	s := intWebStart(t)
	c := s.client(t)

	before := s.get(t, c, "/health")
	if before.Code != http.StatusServiceUnavailable {
		t.Errorf("GET /health with no heartbeat: status %d, want 503", before.Code)
	}
	if !strings.Contains(before.Body, `"heartbeat_age_s":-1`) {
		t.Errorf("GET /health with no heartbeat: body %q lacks heartbeat_age_s -1", before.Body)
	}

	hb := s.env.Paths.Heartbeat()
	if err := intWebWriteFile(hb, `{"at":"`+buildinfo.TS(time.Now())+`"}`); err != nil {
		t.Fatalf("write heartbeat: %v", err)
	}

	after := s.get(t, c, "/health")
	if after.Code != http.StatusOK {
		t.Fatalf("GET /health with fresh heartbeat: status %d, want 200 (body %q)", after.Code, after.Body)
	}
	if !strings.Contains(after.Header.Get("Content-Type"), "application/json") {
		t.Errorf("GET /health Content-Type %q, want application/json", after.Header.Get("Content-Type"))
	}
	if !strings.Contains(after.Body, `"service":"ok"`) || !strings.Contains(after.Body, `"db":"ok"`) {
		t.Errorf("GET /health body %q, want service ok and db ok", after.Body)
	}
}

// ---- INT-WEB-002: cookie, cross-site and certificate-exception behaviour over TLS ----

// The session cookie the real login sets over TLS has the attributes of 17 s6.4: Secure, HttpOnly,
// SameSite=Lax, Path=/, and no Max-Age, Expires or Domain (browser-session cookie scoped to the host).
func TestINT_WEB002_SessionCookieAttributesOverTLS(t *testing.T) {
	s := intWebStart(t)
	c := s.client(t)

	login := s.loginOK(t, c, intWebAdminPW)
	line := intWebSetCookie(login)
	parts := strings.Split(line, ";")
	value := strings.TrimPrefix(strings.TrimSpace(parts[0]), "aam_s=")
	if value == "" {
		t.Fatalf("session cookie has an empty value: %q", line)
	}

	attrs := map[string]bool{}
	for _, p := range parts[1:] {
		attrs[strings.ToLower(strings.TrimSpace(p))] = true
	}
	for _, want := range []string{"secure", "httponly", "samesite=lax", "path=/"} {
		if !attrs[want] {
			t.Errorf("session cookie lacks %q: %q", want, line)
		}
	}
	for a := range attrs {
		for _, bad := range []string{"max-age", "expires", "domain"} {
			if strings.HasPrefix(a, bad) {
				t.Errorf("session cookie has forbidden attribute %q: %q", a, line)
			}
		}
	}
}

// A cookie whose payload or MAC was changed is refused, and the server asks the browser to clear it.
// The byte changed is in the middle of the value, so every change alters the signed bytes.
func TestINT_WEB002_TamperedCookieIsRejectedAndCleared(t *testing.T) {
	s := intWebStart(t)
	c := s.client(t)

	login := s.loginOK(t, c, intWebAdminPW)
	value := strings.TrimPrefix(strings.TrimSpace(strings.Split(intWebSetCookie(login), ";")[0]), "aam_s=")
	if len(value) < 4 {
		t.Fatalf("session cookie too short to tamper: %q", value)
	}
	mid := len(value) / 2
	flip := byte('A')
	if value[mid] == 'A' {
		flip = 'B'
	}
	tampered := value[:mid] + string(flip) + value[mid+1:]

	u, err := url.Parse(s.base)
	if err != nil {
		t.Fatalf("parse base: %v", err)
	}
	c.Jar.SetCookies(u, []*http.Cookie{{Name: "aam_s", Value: tampered, Path: "/", Secure: true, HttpOnly: true}})

	r := s.get(t, c, "/status")
	intWebExpectRedirect(t, "GET /status with tampered cookie", r, "/login?next=%2Fstatus")
	if cleared := intWebSetCookie(r); !strings.Contains(cleared, "Max-Age=0") {
		t.Errorf("tampered cookie: response %q, want the cookie cleared with Max-Age=0", cleared)
	}
}

// Cross-site forms are refused by CrossOriginProtection before the gate or any handler runs (17 s6.3
// step 4, WEB-224). A refused cross-site login sets no cookie and does not count as a sign-in. A
// refused cross-site logout leaves the session intact. Same-origin requests still work.
func TestINT_WEB002_CrossSiteFormsAreRefused(t *testing.T) {
	s := intWebStart(t)
	c := s.client(t)

	cross := map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}
	r := s.do(t, c, http.MethodPost, "/login", url.Values{"password": {intWebAdminPW}, "next": {"/status"}}, cross)
	if r.Code != http.StatusForbidden {
		t.Errorf("cross-site POST /login: status %d, want 403", r.Code)
	}
	if !strings.Contains(r.Body, "AAM Backup did not accept the request") {
		t.Errorf("cross-site POST /login: body lacks the refusal title")
	}
	if got := intWebSetCookie(r); got != "" {
		t.Errorf("cross-site POST /login set a cookie: %q", got)
	}

	foreign := s.do(t, c, http.MethodPost, "/login", url.Values{"password": {intWebAdminPW}, "next": {"/status"}},
		map[string]string{"Origin": "https://evil.example"})
	if foreign.Code != http.StatusForbidden {
		t.Errorf("POST /login with a foreign Origin: status %d, want 403", foreign.Code)
	}
	if got := intWebSetCookie(foreign); got != "" {
		t.Errorf("POST /login with a foreign Origin set a cookie: %q", got)
	}

	s.loginOK(t, c, intWebAdminPW)

	out := s.do(t, c, http.MethodPost, "/logout", nil, cross)
	if out.Code != http.StatusForbidden {
		t.Errorf("cross-site POST /logout: status %d, want 403", out.Code)
	}
	if st := s.get(t, c, "/status"); st.Code != http.StatusOK {
		t.Errorf("session after a refused cross-site logout: GET /status status %d, want 200", st.Code)
	}
}

// The browser exception is bound to one certificate: a client that trusts a different self-signed
// certificate cannot connect to this server, even though the certificate is also self-signed and
// valid. This is the automated part of the SPK-15 question (how a remembered exception behaves); the
// browser memory itself stays a manual check.
func TestINT_WEB002_CertificateExceptionIsBoundToOneCertificate(t *testing.T) {
	s := intWebStart(t)

	other := tempenv.New(t, tempenv.Options{Now: time.Now()})
	otherCert, err := EnsureCert(other.Paths, time.Now(), intWebNames(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("EnsureCert (other): %v", err)
	}
	if string(otherCert.Certificate[0]) == string(s.cert.Certificate[0]) {
		t.Fatalf("two EnsureCert calls returned the same certificate")
	}

	c := s.clientTrusting(t, otherCert)
	resp, err := c.Get(s.base + "/login")
	if err == nil {
		_ = resp.Body.Close()
		t.Fatalf("client trusting another certificate connected (status %d); want a TLS verification error", resp.StatusCode)
	}
	if !strings.Contains(err.Error(), "certificate") {
		t.Errorf("TLS error %q does not name the certificate problem", err.Error())
	}
}

// ---- helpers used above -------------------------------------------------------

// intWebHead returns the first 120 bytes of a body, for failure messages.
func intWebHead(body string) string {
	if len(body) > 120 {
		return body[:120]
	}
	return body
}

// intWebWriteFile writes data to path, creating the parent folder (the run folder of the heartbeat).
func intWebWriteFile(path, data string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(data), 0o600)
}
