package clockcheck_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/clockcheck"
)

// ist is the owner's zone; base is the caller's "now", a whole second so the 1 s Date header is exact.
var ist = time.FixedZone("IST", 5*3600+30*60)
var base = time.Date(2026, 11, 28, 6, 0, 0, 0, ist)

const (
	kOK          = "OK"
	kSKEWED      = "SKEWED"
	kUNVERIFIED  = "UNVERIFIED"
	srcGoogle    = "google"
	srcOffline   = "offline"
	forwardLimit = 8 * 24 * time.Hour
)

// dateValue formats an instant the way a server writes the Date header.
func dateValue(at time.Time) string { return at.UTC().Format(http.TimeFormat) }

// dateHandler answers with the given Date header value; an empty value suppresses the Date header
// (net/http adds one automatically unless the key is present).
func dateHandler(date string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if date == "" {
			w.Header()["Date"] = nil
		} else {
			w.Header().Set("Date", date)
		}
		w.WriteHeader(http.StatusOK)
	}
}

func tlsServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// untrustedTLSServer serves TLS with its own self-signed certificate. httptest.NewTLSServer gives every
// server the SAME built-in certificate, so trusting one server would trust all of them.
func untrustedTLSServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(4242),
		Subject:      pkix.Name{CommonName: "untrusted.example"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  nil,
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// checkerOn points primary and fallback at one server and trusts that server.
func checkerOn(srv *httptest.Server) *clockcheck.Checker {
	c := clockcheck.New()
	c.Client = srv.Client()
	c.URL = srv.URL
	c.URLFallback = srv.URL
	return c
}

// offlineChecker is a checker whose only source answers without a Date header, so the check goes offline.
func offlineChecker(t *testing.T) *clockcheck.Checker {
	t.Helper()
	return checkerOn(tlsServer(t, dateHandler("")))
}

// trustingClient trusts every given httptest TLS server.
func trustingClient(servers ...*httptest.Server) *http.Client {
	pool := x509.NewCertPool()
	for _, s := range servers {
		pool.AddCert(s.Certificate())
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
}

func check(c *clockcheck.Checker, now, last time.Time, p clockcheck.Purpose) clockcheck.Result {
	return c.Check(context.Background(), now, last, p)
}

func mustJSONMap(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("not a JSON object: %q: %v", s, err)
	}
	return m
}

func keySet(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sameKeys(got map[string]any, want ...string) bool {
	sort.Strings(want)
	g := keySet(got)
	if len(g) != len(want) {
		return false
	}
	for i := range g {
		if g[i] != want[i] {
			return false
		}
	}
	return true
}

// CLK-001: small skew, server Date 3 s behind the caller's now.
func TestCLK001_OKSmallSkew(t *testing.T) {
	srv := tlsServer(t, dateHandler(dateValue(base.Add(-3*time.Second))))
	c := checkerOn(srv)
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	if res.Kind != kOK || res.Source != srcGoogle || res.SkewS != 3 {
		t.Fatalf("got %+v, want OK, SkewS 3, google", res)
	}
}

// CLK-002: ahead exactly 5 min is still OK (limit is strict; P166 (4) replaced the 10-minute limit).
func TestCLK002_AheadExactlyLimitIsOK(t *testing.T) {
	srv := tlsServer(t, dateHandler(dateValue(base.Add(-300*time.Second))))
	c := checkerOn(srv)
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	if res.Kind != kOK {
		t.Fatalf("got %+v, want OK at exactly ClockSkewLimit", res)
	}
}

// CLK-003: ahead 5 min 1 s is SKEWED.
func TestCLK003_AheadOverLimitIsSkewed(t *testing.T) {
	srv := tlsServer(t, dateHandler(dateValue(base.Add(-301*time.Second))))
	c := checkerOn(srv)
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	if res.Kind != kSKEWED || res.SkewS != 301 || res.Source != srcGoogle {
		t.Fatalf("got %+v, want SKEWED, SkewS 301, google", res)
	}
}

// CLK-004: behind 5 min 1 s is SKEWED with a negative skew (abs applied to the comparison).
func TestCLK004_BehindOverLimitIsSkewed(t *testing.T) {
	srv := tlsServer(t, dateHandler(dateValue(base.Add(301*time.Second))))
	c := checkerOn(srv)
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	if res.Kind != kSKEWED || res.SkewS != -301 {
		t.Fatalf("got %+v, want SKEWED, SkewS -301", res)
	}
}

// CLK-005: a non-200 status that carries a Date is still used (the OK path, not offline).
func TestCLK005_NonOKStatusWithDateUsesDate(t *testing.T) {
	srv := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", dateValue(base))
		w.WriteHeader(http.StatusBadRequest)
	}))
	c := checkerOn(srv)
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	if res.Kind != kOK || res.Source != srcGoogle {
		t.Fatalf("got %+v, want OK via google path", res)
	}
}

// CLK-006: a 301 is not followed; its own Date is used. The redirect target carries a Date 1 h ahead,
// so following it would yield SKEWED and also show up as a hit on the target.
func TestCLK006_RedirectNotFollowed(t *testing.T) {
	var targetHits atomic.Int32
	target := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		w.Header().Set("Date", dateValue(base.Add(time.Hour)))
		w.WriteHeader(http.StatusOK)
	}))
	origin := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", dateValue(base))
		w.Header().Set("Location", target.URL+"/")
		w.WriteHeader(http.StatusMovedPermanently)
	}))
	c := clockcheck.New()
	c.Client = trustingClient(origin, target)
	c.URL = origin.URL
	c.URLFallback = origin.URL
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	if res.Kind != kOK || res.SkewS != 0 {
		t.Fatalf("got %+v, want OK, SkewS 0 (the 301's Date)", res)
	}
	if n := targetHits.Load(); n != 0 {
		t.Fatalf("redirect target was requested %d times, want 0", n)
	}
}

// CLK-007: no Date header on either source -> offline path.
func TestCLK007_NoDateHeaderGoesOffline(t *testing.T) {
	c := offlineChecker(t)
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	if res.Source != srcOffline || res.Kind != kUNVERIFIED {
		t.Fatalf("got %+v, want offline UNVERIFIED", res)
	}
}

// CLK-007b: primary has no trusted Date, the second HTTPS Date source answers Date = now -> OK via google.
func TestCLK007b_SecondDateSourceAnswers(t *testing.T) {
	t.Run("primary TLS untrusted", func(t *testing.T) {
		primary := untrustedTLSServer(t, dateHandler(dateValue(base.Add(time.Hour)))) // own cert, not trusted by the client below
		fallback := tlsServer(t, dateHandler(dateValue(base)))
		c := clockcheck.New()
		c.Client = trustingClient(fallback)
		c.URL = primary.URL
		c.URLFallback = fallback.URL
		res := check(c, base, time.Time{}, clockcheck.ForFY)
		if res.Kind != kOK || res.SkewS != 0 || res.Source != srcGoogle {
			t.Fatalf("got %+v, want OK, SkewS 0, google", res)
		}
	})
	t.Run("primary has no Date", func(t *testing.T) {
		primary := tlsServer(t, dateHandler(""))
		fallback := tlsServer(t, dateHandler(dateValue(base)))
		c := clockcheck.New()
		c.Client = trustingClient(primary, fallback)
		c.URL = primary.URL
		c.URLFallback = fallback.URL
		res := check(c, base, time.Time{}, clockcheck.ForFY)
		if res.Kind != kOK || res.SkewS != 0 || res.Source != srcGoogle {
			t.Fatalf("got %+v, want OK, SkewS 0, google", res)
		}
	})
}

// CLK-008: unparsable Date (`yesterday`) -> offline path.
func TestCLK008_UnparsableDateGoesOffline(t *testing.T) {
	srv := tlsServer(t, dateHandler("yesterday"))
	c := checkerOn(srv)
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	if res.Source != srcOffline {
		t.Fatalf("got %+v, want offline path", res)
	}
}

// CLK-009: handler hangs past the client timeout (100 ms set on the client); result comes back offline
// well inside the hang time, so the timeout, not the handler, ended the request.
func TestCLK009_TimeoutGoesOffline(t *testing.T) {
	srv := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
		w.Header().Set("Date", dateValue(base))
	}))
	cl := srv.Client()
	cl.Timeout = 100 * time.Millisecond
	c := clockcheck.New()
	c.Client = cl
	c.URL = srv.URL
	c.URLFallback = srv.URL

	start := time.Now()
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	elapsed := time.Since(start)
	if res.Source != srcOffline {
		t.Fatalf("got %+v, want offline path", res)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("check took %v, want within timeout plus margin (<3s)", elapsed)
	}
}

// CLK-010: TLS untrusted with the default client (system roots) -> offline path.
func TestCLK010_TLSUntrustedGoesOffline(t *testing.T) {
	srv := tlsServer(t, dateHandler(dateValue(base)))
	c := clockcheck.New() // default client, does not trust the httptest certificate
	c.URL = srv.URL
	c.URLFallback = srv.URL
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	if res.Source != srcOffline {
		t.Fatalf("got %+v, want offline path", res)
	}
}

// CLK-011: the server answers 2 s after the request with Date = now + 2 s. The elapsed time must be added,
// so skew is about 0, not -2.
func TestCLK011_ElapsedTimeAdded(t *testing.T) {
	srv := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(2 * time.Second)
		w.Header().Set("Date", dateValue(base.Add(2*time.Second)))
		w.WriteHeader(http.StatusOK)
	}))
	c := checkerOn(srv)
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	if res.Kind != kOK || res.Source != srcGoogle {
		t.Fatalf("got %+v, want OK via google", res)
	}
	if res.SkewS < -1 || res.SkewS > 1 {
		t.Fatalf("SkewS = %d, want about 0 (elapsed added; -2 means elapsed was ignored)", res.SkewS)
	}
}

// CLK-012: offline with no run history -> UNVERIFIED, not plausible.
func TestCLK012_OfflineNoHistory(t *testing.T) {
	c := offlineChecker(t)
	res := check(c, base, time.Time{}, clockcheck.ForFY)
	if res.Kind != kUNVERIFIED || res.Source != srcOffline || res.Plausible {
		t.Fatalf("got %+v, want UNVERIFIED offline, Plausible false", res)
	}
}

// CLK-013: behind boundary. now = last - 5 min is not behind; now = last - 5 min - 1 s is SKEWED.
func TestCLK013_OfflineBehindBoundary(t *testing.T) {
	last := base
	t.Run("exactly 5 min behind is not behind", func(t *testing.T) {
		c := offlineChecker(t)
		res := check(c, last.Add(-5*time.Minute), last, clockcheck.ForFY)
		if res.Kind != kUNVERIFIED || res.Source != srcOffline {
			t.Fatalf("got %+v, want UNVERIFIED offline", res)
		}
	})
	t.Run("5 min 1 s behind is SKEWED", func(t *testing.T) {
		c := offlineChecker(t)
		res := check(c, last.Add(-5*time.Minute-time.Second), last, clockcheck.ForFY)
		if res.Kind != kSKEWED || res.Source != srcOffline || res.SkewS != -301 {
			t.Fatalf("got %+v, want SKEWED offline, SkewS -301", res)
		}
	})
}

// CLK-014: forward boundary for ForFY. last + 8 d is not suspect and still plausible; last + 8 d + 1 s is suspect.
func TestCLK014_OfflineForwardBoundaryFY(t *testing.T) {
	last := base
	t.Run("exactly 8 d ahead is not suspect", func(t *testing.T) {
		c := offlineChecker(t)
		res := check(c, last.Add(forwardLimit), last, clockcheck.ForFY)
		if res.Kind != kUNVERIFIED || res.ForwardSuspect {
			t.Fatalf("got %+v, want UNVERIFIED, ForwardSuspect false", res)
		}
		if !res.Plausible {
			t.Fatalf("got %+v, want Plausible true at the exact boundary (same FY)", res)
		}
	})
	t.Run("8 d 1 s ahead is suspect", func(t *testing.T) {
		c := offlineChecker(t)
		res := check(c, last.Add(forwardLimit+time.Second), last, clockcheck.ForFY)
		if res.Kind != kUNVERIFIED || !res.ForwardSuspect {
			t.Fatalf("got %+v, want UNVERIFIED, ForwardSuspect true", res)
		}
		if res.Plausible {
			t.Fatalf("got %+v, want Plausible false when suspect", res)
		}
	})
}

// CLK-015: ForBackup ignores the forward limit.
func TestCLK015_ForBackupIgnoresForward(t *testing.T) {
	last := base
	c := offlineChecker(t)
	res := check(c, last.Add(30*24*time.Hour), last, clockcheck.ForBackup)
	if res.Kind != kUNVERIFIED || res.ForwardSuspect {
		t.Fatalf("got %+v, want UNVERIFIED, ForwardSuspect false", res)
	}
}

// CLK-016: an online OK ignores run history, even when history lies in the future.
func TestCLK016_OnlineOKIgnoresHistory(t *testing.T) {
	srv := tlsServer(t, dateHandler(dateValue(base)))
	c := checkerOn(srv)
	res := check(c, base, base.Add(72*time.Hour), clockcheck.ForFY)
	if res.Kind != kOK {
		t.Fatalf("got %+v, want OK", res)
	}
}

// CLK-017: AllowsFYActions table.
func TestCLK017_AllowsFYActionsTable(t *testing.T) {
	cases := []struct {
		name string
		res  clockcheck.Result
		want bool
	}{
		{"OK", clockcheck.Result{Kind: kOK}, true},
		{"SKEWED", clockcheck.Result{Kind: kSKEWED}, false},
		{"UNVERIFIED", clockcheck.Result{Kind: kUNVERIFIED}, true},
		{"UNVERIFIED+suspect", clockcheck.Result{Kind: kUNVERIFIED, ForwardSuspect: true}, false},
	}
	for _, tc := range cases {
		if got := tc.res.AllowsFYActions(); got != tc.want {
			t.Errorf("%s: AllowsFYActions() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// CLK-017b: AllowsDeadlineAction table.
func TestCLK017b_AllowsDeadlineActionTable(t *testing.T) {
	cases := []struct {
		name string
		res  clockcheck.Result
		want bool
	}{
		{"OK", clockcheck.Result{Kind: kOK}, true},
		{"SKEWED", clockcheck.Result{Kind: kSKEWED}, false},
		{"UNVERIFIED not plausible", clockcheck.Result{Kind: kUNVERIFIED, Plausible: false}, false},
		{"UNVERIFIED+suspect", clockcheck.Result{Kind: kUNVERIFIED, ForwardSuspect: true}, false},
	}
	for _, tc := range cases {
		if got := tc.res.AllowsDeadlineAction(); got != tc.want {
			t.Errorf("%s: AllowsDeadlineAction() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// CLK-017c: UNVERIFIED, plausible, not suspect -> deadline action allowed.
func TestCLK017c_PlausibleOfflineAllowsDeadline(t *testing.T) {
	r := clockcheck.Result{Kind: kUNVERIFIED, Plausible: true, ForwardSuspect: false}
	if !r.AllowsDeadlineAction() {
		t.Fatalf("AllowsDeadlineAction() = false, want true for %+v", r)
	}
}

// CLK-017d: plausible but forward suspect -> no deadline action.
func TestCLK017d_PlausibleButSuspectNoDeadline(t *testing.T) {
	r := clockcheck.Result{Kind: kUNVERIFIED, Plausible: true, ForwardSuspect: true}
	if r.AllowsDeadlineAction() {
		t.Fatalf("AllowsDeadlineAction() = true, want false for %+v", r)
	}
}

// CLK-017e: FY mismatch inside the slack. Offline, last = 2026-04-01 00:02 IST, now = 2026-03-31 23:58 IST.
// Not behind (4 min, inside 5 min slack) but the FY differs, so Plausible is false. FY actions still allowed.
func TestCLK017e_FYMismatchInsideSlack(t *testing.T) {
	last := time.Date(2026, 4, 1, 0, 2, 0, 0, ist)
	now := time.Date(2026, 3, 31, 23, 58, 0, 0, ist)
	c := offlineChecker(t)
	res := check(c, now, last, clockcheck.ForFY)
	if res.Kind != kUNVERIFIED || res.Plausible {
		t.Fatalf("got %+v, want UNVERIFIED, Plausible false", res)
	}
	if res.AllowsDeadlineAction() {
		t.Fatalf("AllowsDeadlineAction() = true, want false")
	}
	if !res.AllowsFYActions() {
		t.Fatalf("AllowsFYActions() = false, want true")
	}
}

// CLK-017f: Check computes Plausible true within the same FY. Both sources fail.
// last = 2026-11-26 02:00 IST, now = 2026-11-28 06:00 IST.
func TestCLK017f_CheckPlausibleSameFY(t *testing.T) {
	last := time.Date(2026, 11, 26, 2, 0, 0, 0, ist)
	now := time.Date(2026, 11, 28, 6, 0, 0, 0, ist)
	c := offlineChecker(t)
	res := check(c, now, last, clockcheck.ForFY)
	if res.Kind != kUNVERIFIED || !res.Plausible || res.ForwardSuspect {
		t.Fatalf("got %+v, want UNVERIFIED, Plausible true, ForwardSuspect false", res)
	}
	if !res.AllowsDeadlineAction() {
		t.Fatalf("AllowsDeadlineAction() = false, want true")
	}
}

// CLK-017g: Check computes Plausible true across April 1 (last in FY25-26, now in FY26-27).
// last = 2026-03-31 22:00 IST, now = 2026-04-01 06:00 IST.
func TestCLK017g_CheckPlausibleAcrossAprilFirst(t *testing.T) {
	last := time.Date(2026, 3, 31, 22, 0, 0, 0, ist)
	now := time.Date(2026, 4, 1, 6, 0, 0, 0, ist)
	c := offlineChecker(t)
	res := check(c, now, last, clockcheck.ForFY)
	if res.Kind != kUNVERIFIED || !res.Plausible {
		t.Fatalf("got %+v, want UNVERIFIED, Plausible true", res)
	}
}

// CLK-017h: Plausible false past the day limit, ForBackup (no forward suspect for backup).
// last = now - 9 d.
func TestCLK017h_ImplausibleBeyondDayLimitForBackup(t *testing.T) {
	last := base.Add(-9 * 24 * time.Hour)
	c := offlineChecker(t)
	res := check(c, base, last, clockcheck.ForBackup)
	if res.Kind != kUNVERIFIED || res.ForwardSuspect || res.Plausible {
		t.Fatalf("got %+v, want UNVERIFIED, ForwardSuspect false, Plausible false", res)
	}
}

// CLK-018: DetailJSON and SettingJSON keys, per 03 s3.6 and s3.7.
func TestCLK018_DetailAndSettingJSONShapes(t *testing.T) {
	t.Run("OK", func(t *testing.T) {
		r := clockcheck.Result{Kind: kOK, SkewS: 3, Source: srcGoogle}
		m := r.DetailJSON()
		if !sameKeys(m, "result", "skew_s", "source") {
			t.Fatalf("DetailJSON keys = %v, want exactly result, skew_s, source", keySet(m))
		}
		if m["result"] != kOK || m["source"] != srcGoogle {
			t.Fatalf("DetailJSON = %v", m)
		}
	})
	t.Run("SKEWED", func(t *testing.T) {
		r := clockcheck.Result{Kind: kSKEWED, SkewS: -601, Source: srcGoogle}
		m := r.DetailJSON()
		if !sameKeys(m, "result", "skew_s", "source") {
			t.Fatalf("DetailJSON keys = %v, want exactly result, skew_s, source", keySet(m))
		}
	})
	t.Run("UNVERIFIED adds plausible", func(t *testing.T) {
		r := clockcheck.Result{Kind: kUNVERIFIED, Source: srcOffline, Plausible: true}
		m := r.DetailJSON()
		if !sameKeys(m, "result", "skew_s", "source", "plausible") {
			t.Fatalf("DetailJSON keys = %v, want result, skew_s, source, plausible", keySet(m))
		}
		if m["plausible"] != true {
			t.Fatalf("plausible = %v, want true", m["plausible"])
		}
	})
	t.Run("forward_suspect only when true", func(t *testing.T) {
		r := clockcheck.Result{Kind: kUNVERIFIED, Source: srcOffline, ForwardSuspect: true}
		m := r.DetailJSON()
		if !sameKeys(m, "result", "skew_s", "source", "plausible", "forward_suspect") {
			t.Fatalf("DetailJSON keys = %v, want ... forward_suspect", keySet(m))
		}
		if m["forward_suspect"] != true {
			t.Fatalf("forward_suspect = %v, want true", m["forward_suspect"])
		}
	})
	t.Run("SettingJSON shape", func(t *testing.T) {
		r := clockcheck.Result{Kind: kSKEWED, SkewS: 601, Source: srcGoogle}
		m := mustJSONMap(t, r.SettingJSON(base))
		if !sameKeys(m, "result", "at", "skew_s") {
			t.Fatalf("SettingJSON keys = %v, want exactly result, at, skew_s", keySet(m))
		}
		if m["result"] != kSKEWED {
			t.Fatalf("result = %v, want SKEWED", m["result"])
		}
		if _, ok := m["at"].(string); !ok {
			t.Fatalf("at = %v (%T), want a timestamp string", m["at"], m["at"])
		}
		if m["skew_s"] != float64(601) {
			t.Fatalf("skew_s = %v, want 601", m["skew_s"])
		}
	})
}

// CLK-019: component row owned by the RUN tests (runner prepare SKEWED -> FAILED AAM-CLK-03, no retry).
// Listed here for traceability only; the fake checker lives in the runner test package.
func TestCLK019_RunnerPrepareSkewedOwnedByRunTests(t *testing.T) {
	t.Skip("CLK-019 is owned by the runner RUN tests (27 s13); traceability row only, not testable in clockcheck")
}
