//go:build livebox

package app

// C14 of docs/v2-lean/plan/LIVEBOX_GO_TESTMATRIX_2026-11-29.md: the lane environment of the live-box harness.
// It builds, under one lane root, everything the real composed app needs (paths, store, secrets, config.toml,
// rclone copy, source tree), the harness seams (cloud target, mail sink, clock-check server, NAS spies) and the
// app itself through compose(). No product code is changed; fakes live here and in package livebox only.
//
// The lane root is <lb.root>\<lb.stamp>\<lb.lane>. Folders below it use short names (the 260-character limit):
//   aam (data root), bin (rclone copy), src (source), bucket (local "GCS"), nas (NAS share folder), ev (evidence).

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/livebox"
	"aam/internal/mail"
	"aam/internal/nas"
	"aam/internal/password"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/fakeclock"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/web"
	"aam/internal/winsys"
)

// Flags of TestLiveboxLane. They are registered at package init, so a compiled test binary takes them directly
// (livebox.test.exe -test.run ^TestLiveboxLane$ -test.timeout 0 -lb.lane s14 ...).
var (
	lbLaneFlag  = flag.String("lb.lane", "", "lane name, short (for example s14); empty skips the test")
	lbStamp     = flag.String("lb.stamp", "", "run stamp; the lane root is <lb.root>\\<stamp>\\<lane>")
	lbStart     = flag.String("lb.start", "2026-12-25", "first simulated day, YYYY-MM-DD (IST)")
	lbDays      = flag.Int("lb.days", 14, "number of simulated days")
	lbRoot      = flag.String("lb.root", `C:\AAMLivebox`, "base folder of all lanes (the lane root is <root>\\<stamp>\\<lane>)")
	lbExpCommit = flag.String("lb.expected-commit", "", "commit the binary must have been built from (S-GO-1)")
	lbRetention = flag.Int("lb.retention-days", 730, "nas.versions_retention_days")
	lbLargeMB   = flag.Int("lb.large-file-mb", 50, "size of the monthly large file in MB")
	lbDev       = flag.Bool("lb.dev", false, "dev PC mode: small floors and caps, no pause waits, S-GO-1 dirty build tolerated")
	lbProdRoots = flag.String("lb.prod-roots", "", "comma separated production roots the lane must stay out of (S-GO-3); required")
	lbNASHost   = flag.String("lb.nas-host", "", "IPv4 of this machine for the admin-share NAS path (default: first non-loopback IPv4)")
	lbScale     = flag.Int("lb.scale", 300, "files of the seed tree of each FY folder")
	lbSeed      = flag.String("lb.seed", "livebox", "churn seed")
	lbResume    = flag.Bool("lb.resume", false, "continue an existing lane after its last complete day")
	lbRcloneSrc = flag.String("lb.rclone-src", "", "path of the pinned rclone.exe to copy into the lane (default: v2\\third_party\\rclone\\v1.76.0)")
	lbInject    = flag.String("lb.inject", "", "guard events, comma separated YYYY-MM-DD=kind (mass_delete, shrink, wipe), applied to the configured FY folder")
	lbDrainMin  = flag.Int("lb.drain-minutes", 10, "real-time cap of one drain; longer is a harness FAIL")
	lbMode      = flag.String("lb.mode", "fy", "source.mode of the lane: fy (year folders, the S14 lane) or whole_drive (the whole-drive lane, six days)")
	lbSinkHours = flag.Int("lb.sink-rotate-hours", 12, "real hours after which the SMTP sink is replaced")
)

const (
	lbRcloneSHA256 = "acd80683e23151e93bbe0d6ffa74d26e542ec510332f630beecb9944f8d1a623" // rclone v1.76.0 windows/amd64
	lbSMTPUser     = "alerts@aam-lane.invalid"
	lbSMTPPass     = "lane-smtp-pass"
	lbReportsAddr  = "reports@aam-lane.invalid"
	lbNASUser      = "livebox"
	lbNASPass      = "lane-nas-pass"
	lbAdminPass    = "lane-admin-pass-1"
	lbViewerPass   = "lane-viewer-pass-1"
	lbWoLMAC       = "02:00:00:aa:bb:cc"
	lbWoLBroadcast = "192.0.2.255"
	lbBucketName   = "livebox-lane"
)

// lbDPAPI is the real DPAPI cipher (the box and the dev PC are Windows).
type lbDPAPI struct{}

func (lbDPAPI) Protect(b []byte) ([]byte, error)   { return winsys.Protect(b) }
func (lbDPAPI) Unprotect(b []byte) ([]byte, error) { return winsys.Unprotect(b) }

// lbSinks keeps the loopback SMTP sink and replaces it every few real hours (the sink's certificate is valid
// for 24 real hours). Every mail of a replaced sink is kept. The mail seam follows the current sink.
type lbSinks struct {
	t     *testing.T
	every time.Duration

	mu   sync.RWMutex
	cur  *smtpsink.Sink
	born time.Time
	old  []smtpsink.Mail

	down atomic.Bool // fault smtp_down: the mail server refuses the connection
}

func newLbSinks(t *testing.T, every time.Duration) *lbSinks {
	s := &lbSinks{t: t, every: every}
	s.cur = smtpsink.Start(t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: lbSMTPUser, AuthPass: lbSMTPPass})
	s.born = time.Now()
	return s
}

// send is the notify send function: it points the product's mail settings at the current sink.
func (s *lbSinks) send(ctx context.Context, set mail.Settings, pw string, m mail.Mail) mail.Result {
	s.mu.RLock()
	cur := s.cur
	s.mu.RUnlock()
	host, port := cur.Addr()
	set.Host = host
	set.Port = port
	set.RootCAs = cur.CA()
	if s.down.Load() {
		set.Port = 1 // nothing listens there
	}
	return mail.SendWith(ctx, set, pw, m, mail.Options{
		Backoff:  []time.Duration{50 * time.Millisecond, 200 * time.Millisecond},
		Attempts: 3,
		Timeout:  20 * time.Second,
	})
}

// rotateIfDue replaces the sink when it is older than every. Call it only while no mail is being sent
// (between drains).
func (s *lbSinks) rotateIfDue() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.born) < s.every {
		return
	}
	s.old = append(s.old, s.cur.Mails()...)
	s.cur.Close()
	s.cur = smtpsink.Start(s.t, smtpsink.Options{STARTTLS: true, RequireAuth: true, AuthUser: lbSMTPUser, AuthPass: lbSMTPPass})
	s.born = time.Now()
}

// mails returns every mail accepted so far, in arrival order.
func (s *lbSinks) mails() []smtpsink.Mail {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := append([]smtpsink.Mail(nil), s.old...)
	return append(out, s.cur.Mails()...)
}

// lbConf is the parsed flag set.
type lbConf struct {
	Lane, Stamp, Root, ExpCommit, ProdRootsRaw, NASHost, Seed, RcloneSrc, Mode string
	Start                                                                fy.Date
	Days, Retention, LargeMB, Scale                                      int
	Dev, Resume                                                          bool
	ProdRoots                                                            []string
	Inject                                                               map[string]string // YYYY-MM-DD -> guard kind
	DrainCap                                                             time.Duration
	SinkEvery                                                            time.Duration
}

var lbLaneRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,16}$`)

func lbParseFlags() (lbConf, error) {
	c := lbConf{
		Lane: *lbLaneFlag, Stamp: *lbStamp, Root: *lbRoot, ExpCommit: *lbExpCommit, ProdRootsRaw: *lbProdRoots,
		NASHost: *lbNASHost, Seed: *lbSeed, RcloneSrc: *lbRcloneSrc, Mode: *lbMode,
		Days: *lbDays, Retention: *lbRetention, LargeMB: *lbLargeMB, Scale: *lbScale,
		Dev: *lbDev, Resume: *lbResume,
		DrainCap:  time.Duration(*lbDrainMin) * time.Minute,
		SinkEvery: time.Duration(*lbSinkHours) * time.Hour,
		Inject:    map[string]string{},
	}
	if !lbLaneRE.MatchString(c.Lane) || !lbLaneRE.MatchString(c.Stamp) {
		return c, fmt.Errorf("-lb.lane %q and -lb.stamp %q must be 1-16 characters of A-Z a-z 0-9 _ -", c.Lane, c.Stamp)
	}
	d, err := fy.ParseDate(*lbStart)
	if err != nil {
		return c, fmt.Errorf("-lb.start: %w", err)
	}
	c.Start = d
	if c.Days < 1 {
		return c, errors.New("-lb.days must be >= 1")
	}
	if c.Mode != "fy" && c.Mode != "whole_drive" {
		return c, fmt.Errorf("-lb.mode %q must be fy or whole_drive", c.Mode)
	}
	if c.Retention < 7 || c.Retention > 3650 {
		return c, errors.New("-lb.retention-days must be 7..3650 (nas.versions_retention_days)")
	}
	if c.Scale < 3 {
		return c, errors.New("-lb.scale must be >= 3")
	}
	for _, r := range strings.Split(c.ProdRootsRaw, ",") {
		if r = strings.TrimSpace(r); r != "" {
			c.ProdRoots = append(c.ProdRoots, r)
		}
	}
	for _, kv := range strings.Split(*lbInject, ",") {
		kv = strings.TrimSpace(kv)
		if kv == "" {
			continue
		}
		day, kind, ok := strings.Cut(kv, "=")
		if !ok {
			return c, fmt.Errorf("-lb.inject %q is not YYYY-MM-DD=kind", kv)
		}
		if _, err := fy.ParseDate(day); err != nil {
			return c, fmt.Errorf("-lb.inject %q: %w", kv, err)
		}
		c.Inject[day] = kind
	}
	return c, nil
}

// lbEnv is one lane environment.
type lbEnv struct {
	Conf       lbConf
	LaneRoot   string
	Paths      paths.Paths
	SrcDir     string
	BucketDir  string
	NASDir     string // local folder behind the NAS share
	EvDir      string
	NASPath    string // \\host\C$\...\nas
	BoxIP      string
	LaneCfgSHA string

	Clock      *fakeclock.Clock
	DB         *store.DB
	Secrets    *secrets.Store
	Cfg        *config.Config
	App        *App
	Web        http.Handler
	Sinks      *lbSinks
	Spies      *livebox.NASSpies
	Cloud      *livebox.CloudTarget
	NASDeps    nas.Deps
	ClockURL   string
	LaneRclone string
	RcloneSHA  string
	Log        *slog.Logger

	ClockSkew atomic.Int64 // nanoseconds the internet time differs from the PC clock
	DiskLow   atomic.Bool  // the PC disk is almost full
	logFile   *os.File
}

// lbFirstIPv4 returns the first non-loopback IPv4 address of this machine.
func lbFirstIPv4() (string, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() && !ipn.IP.IsLinkLocalUnicast() {
			return ipn.IP.String(), nil
		}
	}
	return "", errors.New("no non-loopback IPv4 address found; pass -lb.nas-host")
}

// lbAdminShare maps a local drive path to its admin share UNC path on host (C:\a\b -> \\host\C$\a\b).
func lbAdminShare(host, local string) (string, error) {
	if len(local) < 3 || local[1] != ':' || local[2] != '\\' {
		return "", fmt.Errorf("%q is not a drive path", local)
	}
	return `\\` + host + `\` + strings.ToUpper(local[:1]) + `$` + local[2:], nil
}

func lbSHA256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func lbCopyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// lbFindRcloneSrc locates the pinned rclone: the flag, else v2\third_party\rclone\v1.76.0 above the package dir.
func lbFindRcloneSrc(flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for i := 0; i < 6; i++ {
		cand := filepath.Join(dir, "third_party", "rclone", "v1.76.0", "rclone.exe")
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
		dir = filepath.Dir(dir)
	}
	return "", errors.New("pinned rclone.exe not found; pass -lb.rclone-src")
}

func lbConfigTOML(c lbConf, e *lbEnv) string {
	q := func(s string) string { return "'" + s + "'" } // TOML literal string: no escapes, paths are safe
	return fmt.Sprintf(`schema_version = 1
firm_name = "Livebox Lane"

[source]
mode = %q
path = %s

[fy]
overlap_activate_on = "01-01"
old_year_deadline = "04-30"

[cloud]
bucket = %q
prefix = ""
schedule = "daily 02:01"
max_hours = 6
bwlimit = ""
seed_bwlimit = "off"

[nas]
path = %s
username = %q
schedule = "daily 21:01"
max_hours = 4
bwlimit = ""
versions_retention_days = %d
shutdown_after_backup = true

[nas.wol]
enabled = true
mac = %q
broadcast = %q

[guards]
max_delete_files = 500
max_delete_percent = 10.0
min_delete_floor_files = 20

[rclone]
no_output_minutes = 45

[jobs]
audit_max_hours = 8
weekly_report = true
monthly_report = true

[notifications]
smtp_host = "127.0.0.1"
smtp_port = 2525
smtp_username = %q
sender = %q
alerts = [%q]
reports = [%q]
healthcheck_url = ""

[dashboard]
listen = "127.0.0.1:8443"
public_url = "https://livebox.invalid:8443/"
`, c.Mode, q(e.SrcDir), lbBucketName, q(e.NASPath), lbNASUser, c.Retention, lbWoLMAC, lbWoLBroadcast,
		lbSMTPUser, lbSMTPUser, lbSMTPUser, lbReportsAddr)
}

// newLbEnv builds the whole lane environment. On a resume the existing lane files are reused.
func newLbEnv(t *testing.T, c lbConf) (*lbEnv, error) {
	e := &lbEnv{Conf: c}
	e.LaneRoot = filepath.Join(c.Root, c.Stamp, c.Lane)
	e.Paths = paths.New(filepath.Join(e.LaneRoot, "aam"), filepath.Join(e.LaneRoot, "bin"))
	e.SrcDir = filepath.Join(e.LaneRoot, "src")
	e.BucketDir = filepath.Join(e.LaneRoot, "bucket")
	e.NASDir = filepath.Join(e.LaneRoot, "nas")
	e.EvDir = filepath.Join(e.LaneRoot, "ev")

	if len(e.LaneRoot) > 120 {
		return nil, fmt.Errorf("lane root %q is %d characters; keep it short (260-character limit)", e.LaneRoot, len(e.LaneRoot))
	}
	if _, err := os.Stat(e.Paths.DB()); err == nil && !c.Resume {
		return nil, fmt.Errorf("lane %s already exists; use -lb.resume or a new -lb.stamp", e.LaneRoot)
	}
	if _, err := os.Stat(e.Paths.DB()); err != nil && c.Resume {
		return nil, fmt.Errorf("-lb.resume given but %s has no database", e.Paths.DB())
	}

	boxIP := c.NASHost
	if boxIP == "" {
		ip, err := lbFirstIPv4()
		if err != nil {
			return nil, err
		}
		boxIP = ip
	}
	e.BoxIP = boxIP
	nasPath, err := lbAdminShare(boxIP, e.NASDir)
	if err != nil {
		return nil, err
	}
	e.NASPath = nasPath

	for _, d := range []string{e.LaneRoot, e.Paths.Root, e.Paths.Bin, e.SrcDir, e.BucketDir, e.NASDir, e.EvDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	if err := e.Paths.EnsureDirs(); err != nil {
		return nil, err
	}

	// rclone: the lane copy of the pinned binary (S-GO-5).
	src, err := lbFindRcloneSrc(c.RcloneSrc)
	if err != nil {
		return nil, err
	}
	e.LaneRclone = e.Paths.RcloneExe()
	if sum, err := lbSHA256File(e.LaneRclone); err != nil || sum != lbRcloneSHA256 {
		if err := lbCopyFile(src, e.LaneRclone); err != nil {
			return nil, fmt.Errorf("copy rclone: %w", err)
		}
	}
	if e.RcloneSHA, err = lbSHA256File(e.LaneRclone); err != nil {
		return nil, err
	}

	// config.toml, written and loaded the way setup would (fake local addresses so the NAS host is "not local").
	if err := os.WriteFile(e.Paths.Config(), []byte(lbConfigTOML(c, e)), 0o600); err != nil {
		return nil, err
	}
	cfgEnv := config.DefaultEnv()
	cfgEnv.LocalNames = func() []string { return []string{"localhost", "livebox-harness"} }
	cfgEnv.LocalIPs = func() []net.IP { return []net.IP{net.ParseIP("192.0.2.1")} }
	cfg, warns, err := config.LoadAndValidate(e.Paths.Config(), cfgEnv)
	if err != nil {
		return nil, fmt.Errorf("lane config.toml: %w", err)
	}
	_ = warns // no weekly_audit schedule: the weekly full check runs inside the backup on check nights (P118, P120)
	e.Cfg = cfg
	if e.LaneCfgSHA, err = lbSHA256File(e.Paths.Config()); err != nil {
		return nil, err
	}

	// clock
	startAt := c.Start.Start()
	e.Clock = fakeclock.New(startAt)

	// store
	mode := store.ModeCreate
	if c.Resume {
		mode = store.ModeService
	}
	db, _, err := store.Open(context.Background(), store.OpenOptions{Mode: mode, Root: e.Paths.Root, Now: e.Clock.Now})
	if err != nil {
		return nil, fmt.Errorf("store open: %w", err)
	}
	e.DB = db
	t.Cleanup(func() { _ = db.Close() })

	// secrets (real DPAPI)
	e.Secrets = secrets.Open(e.Paths.Secrets(), lbDPAPI{})
	if !c.Resume {
		if err := e.Secrets.Create(); err != nil {
			return nil, fmt.Errorf("secrets create: %w", err)
		}
		for name, v := range map[string]string{secrets.NameSMTPPassword: lbSMTPPass, secrets.NameNASPassword: lbNASPass} {
			if _, err := e.Secrets.Set(name, []byte(v)); err != nil {
				return nil, fmt.Errorf("secrets set %s: %w", name, err)
			}
		}
		// installed_at as setup would write it, and the dashboard passwords.
		adminHash, err := password.Hash(lbAdminPass, rand.Reader)
		if err != nil {
			return nil, err
		}
		viewerHash, err := password.Hash(lbViewerPass, rand.Reader)
		if err != nil {
			return nil, err
		}
		err = db.Write(context.Background(), func(tx *store.Tx) error {
			if err := tx.SetTime(context.Background(), store.KeyInstalledAt, startAt); err != nil {
				return err
			}
			// What setup writes for the cloud (baseline_since, first_run); the NAS has no setup step, so the harness gives it the same first-run flag.
			if err := tx.SetTime(context.Background(), store.KeyBaselineSince("cloud"), startAt); err != nil {
				return err
			}
			for _, tg := range []string{"cloud", "nas"} {
				if err := tx.SetSetting(context.Background(), store.KeyFirstRun(tg), "1"); err != nil {
					return err
				}
			}
			if err := tx.SetSetting(context.Background(), "admin_hash", adminHash); err != nil {
				return err
			}
			return tx.SetSetting(context.Background(), "viewer_hash", viewerHash)
		})
		if err != nil {
			return nil, fmt.Errorf("seed settings: %w", err)
		}
	}

	// app log (Warn and above) into the evidence folder
	lf, err := os.OpenFile(filepath.Join(e.EvDir, "app.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	e.logFile = lf
	t.Cleanup(func() { _ = lf.Close() })
	e.Log = slog.New(slog.NewTextHandler(lf, &slog.HandlerOptions{Level: slog.LevelWarn}))

	// seams
	e.Sinks = newLbSinks(t, c.SinkEvery)
	e.Cloud, err = livebox.NewCloudTarget(e.LaneRoot, e.BucketDir)
	if err != nil {
		return nil, err
	}
	e.Spies, err = livebox.NewNASSpies(livebox.NASSpyConfig{
		BoxIP:        boxIP,
		WoLMAC:       lbWoLMAC,
		WoLBroadcast: lbWoLBroadcast,
		Now:          e.Clock.Now,
		Advance:      e.Clock.Advance,
		FreeBytes:    1 << 40,
	})
	if err != nil {
		return nil, err
	}
	e.NASDeps = e.Spies.Deps(nas.Deps{
		Now:         e.Clock.Now,
		Log:         e.Log,
		ClockResult: NASClockResult(db),
		Secrets:     liveNASSecrets{store: e.Secrets},
		Settings:    nasSettings{db: db},
	})

	clockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", e.Clock.Now().Add(time.Duration(e.ClockSkew.Load())).UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(clockSrv.Close)
	e.ClockURL = clockSrv.URL
	chk := &clockcheck.Checker{Client: clockSrv.Client(), URL: clockSrv.URL, URLFallback: clockSrv.URL}

	seams := composeSeams{nas: e.NASDeps, clock: chk, mailSend: e.Sinks.send, cloud: e.Cloud}
	if c.Dev {
		seams.diskFree = diskfree.Fake // the dev PC is nearly full; the box uses the real call (nil)
	}
	base := seams.diskFree
	if base == nil {
		base = winsys.DiskFreeBytes
	}
	seams.diskFree = func(p string) (int64, error) {
		if e.DiskLow.Load() {
			return 1 << 20, nil
		}
		return base(p)
	}
	app, err := compose(e.Paths, cfg, e.Secrets, e.Log, db, e.Clock.Now, c20cEventLog{}, seams)
	if err != nil {
		return nil, fmt.Errorf("compose: %w", err)
	}
	e.App = app

	srv, err := web.New(app.webDeps())
	if err != nil {
		return nil, fmt.Errorf("web.New: %w", err)
	}
	e.Web = srv.Handler()
	return e, nil
}

// webDo sends one request straight into the dashboard handler (no socket) and returns code, body, the
// aam_s cookie the response sets ("name=value", empty when none) and the Location header.
func (e *lbEnv) webDo(method, target string, form url.Values, cookie string) (int, string, string, string) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, "https://livebox.invalid:8443"+target, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	rec := httptest.NewRecorder()
	e.Web.ServeHTTP(rec, req)
	res := rec.Result()
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	newCookie := ""
	for _, c := range res.Cookies() {
		if c.Name == "aam_s" && c.Value != "" {
			newCookie = c.Name + "=" + c.Value
		}
	}
	return res.StatusCode, string(b), newCookie, res.Header.Get("Location")
}

// login returns the session cookie of the role ("admin" or "viewer").
func (e *lbEnv) login(role string) (string, error) {
	name, pw := "User", lbViewerPass
	if role == "admin" {
		name, pw = "Admin", lbAdminPass
	}
	code, _, cookie, _ := e.webDo(http.MethodPost, "/login", url.Values{"name": {name}, "password": {pw}, "next": {"/status"}}, "")
	if code != http.StatusSeeOther || cookie == "" {
		return "", fmt.Errorf("login as %s answered HTTP %d (cookie set: %t)", role, code, cookie != "")
	}
	return cookie, nil
}

// lbIST is the IST zone of the product.
func lbIST() *time.Location { return buildinfo.IST() }
