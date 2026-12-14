package app

// The rig of e2e_manual_resolution_test.go: the composed app with a person at the dashboard.
//
// What is real: compose() (store, runner, scheduler, notifier, maintenance), the dashboard handler (web.New over
// App.webDeps, so the real session, confirm-token and audit code), the login (POST /login with a password), and
// the buttons (the forms are read from the page that GET /status returns and sent as a browser sends them).
// What is fake: rclone (fakerclone with a script and a state directory that stands for the destination), the NAS
// power (a model of the wake-up packet and port 445), the SMTP server (loopback sink), the clock and the clock
// check. Nothing reaches a network, a share or the real Event Log.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"html"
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
	"syscall"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/core/verify"
	"aam/internal/nas"
	"aam/internal/notify"
	"aam/internal/password"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/testsupport"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/fakewin"
	"aam/internal/testsupport/smtpsink"
	"aam/internal/testsupport/tempenv"
	"aam/internal/web"
	"aam/internal/winsys"
)

const (
	mrHost     = "aam.test"
	mrPerson   = "Meera"
	mrPassword = "Meera-Pass-2026!"
	mrAlert    = "ops@example.test"
	mrMarker   = "0123456789abcdef0123456789abcdef"
	mrNewMark  = "fedcba9876543210fedcba9876543210"
)

// mrNAS is the power model of the NAS. A magic packet wakes it only when canWake is true. Port 445 answers only
// while it is awake.
type mrNAS struct {
	mu      sync.Mutex
	awake   bool
	canWake bool
	packets int
}

func (n *mrNAS) set(awake, canWake bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.awake, n.canWake = awake, canWake
}

func (n *mrNAS) dial(context.Context, string, string) (net.Conn, error) {
	n.mu.Lock()
	up := n.awake
	n.mu.Unlock()
	if !up {
		return nil, errors.New("connection refused")
	}
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

func (n *mrNAS) sendUDP(string, []byte) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.packets++
	if n.canWake {
		n.awake = true
	}
	return nil
}

// mrWNet is the share login of the NAS: it accepts the one password the NAS has now, and refuses any other with
// Win32 1326 (the user name or password is wrong), as Windows does.
type mrWNet struct {
	w     *mr
	inner winsys.WNet
}

func (n mrWNet) Add(remote, user, pw string, explicit bool) error {
	if explicit && pw != n.w.nasPassword() {
		return fmt.Errorf("mr: WNet Add %s: %w", remote, syscall.Errno(1326))
	}
	return n.inner.Add(remote, user, pw, explicit)
}

func (n mrWNet) Cancel(remote string, force bool) error { return n.inner.Cancel(remote, force) }

// mr is one rig: one destination ("nas" or "cloud") in year-folder mode.
type mr struct {
	t     *testing.T
	env   *tempenv.Env
	sink  *smtpsink.Sink
	a     *App
	h     http.Handler
	dest  string
	nas   *mrNAS
	state string // the directory that stands for the destination
	run   time.Duration
	mono  atomic.Int64
	next  time.Time    // the next night to run, set by night()
	nasPw atomic.Value // the password the NAS accepts now (string)
}

type mrOpts struct {
	dest      string    // "nas" (default) or "cloud"
	wol       bool      // NAS: wake-up packet on
	installed time.Time // when AAM was installed (default: one hour before the start); before the FY start, the old year is active
	now       time.Time // the start of the clock (default: 28 Nov 2026 18:00 IST, the previous year is closed)
	mut       func(*config.Config)
}

// newMR composes the app. The destination is a steady, adopted one: its marker is in the state directory, the
// store holds the same id, and both year folders have a good backup. A case that needs another start changes it.
func newMR(t *testing.T, o mrOpts) *mr {
	t.Helper()
	if o.dest == "" {
		o.dest = "nas"
	}
	env := tempenv.New(t, tempenv.Options{Now: o.now, Secrets: map[string]string{
		secrets.NameSMTPPassword: c20cSMTPPass,
		secrets.NameNASPassword:  e2eCNASPass,
	}})
	for _, fyName := range []string{e2eCFYCur, e2eCFYPrev} {
		dir := filepath.Join(env.SourceDir, fyName)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sink := c20cSink(t)
	cfg := c20cConfig(env, sink)
	cfg.Source.Mode = "fy"
	cfg.Notifications.Alerts = []string{mrAlert}
	cfg.Cloud.Schedule = "off"
	w := &mr{t: t, env: env, sink: sink, dest: o.dest, nas: &mrNAS{awake: true, canWake: true}, state: t.TempDir()}
	switch o.dest {
	case "nas":
		cfg.NAS = &config.NAS{
			Path: e2eCNASPath, Username: "svc-aam", Schedule: "daily 01:00", MaxHours: 6, VersionsRetentionDays: 90,
		}
		if o.wol {
			cfg.NAS.WOL = config.WOL{Enabled: true, MAC: e2eCWOLMAC, Broadcast: e2eCWOLBcast}
		}
	case "cloud":
		cfg.Cloud.Schedule = "daily 01:00"
	}
	// A configuration that the Settings page accepts when the person saves a change (it validates the whole file).
	cfg.SchemaVersion = 1
	cfg.Cloud.Bucket = "aam-test-bucket"
	if o.mut != nil {
		o.mut(cfg)
	}

	// The clock starts one hour before the install, so nothing is due, and no night is "missed".
	ctx := context.Background()
	installed := o.installed
	if installed.IsZero() {
		installed = env.Clock.Now().Add(-time.Hour)
	}
	if err := env.DB.Write(ctx, func(tx *store.Tx) error {
		if err := tx.SetTime(ctx, store.KeyInstalledAt, installed); err != nil {
			return err
		}
		return tx.SetTime(ctx, store.KeyBaselineSince(o.dest), env.Clock.Now().Add(-90*24*time.Hour))
	}); err != nil {
		t.Fatalf("seed install: %v", err)
	}

	fw := fakewin.New(t, nil)
	fw.ScriptTool("shutdown", winsys.ToolResult{Exit: 0})
	var hits atomic.Int64
	seams := composeSeams{
		clock: m4Clock(t, env, 0, &hits), mailSend: c20cMailSend(sink), diskFree: diskfree.Fake,
		snapshots: &winsys.FakeSnapshots{},
		sleep:     func(_ context.Context, d time.Duration) error { w.advance(d); return nil }, mono: func() time.Duration { return time.Duration(w.mono.Load()) },
	}
	if o.dest == "nas" {
		seams.nas = nas.Deps{
			Sleep: func(_ context.Context, d time.Duration) error { w.advance(d); return nil }, Dial: w.nas.dial, SendUDP: w.nas.sendUDP,
			WNet: mrWNet{w: w, inner: fw}, DiskFree: func(string) (int64, error) { return 1 << 40, nil }, RunTool: fw.RunSystemTool,
			LocalAddrs: func() ([]net.IP, string, error) { return []net.IP{net.ParseIP("10.0.0.9")}, "aam-test-host", nil },
			LookupIP:   func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("10.0.0.5")}, nil },
		}
	} else {
		seams.cloud = &c20cTarget{}
	}
	a, err := compose(env.Paths, cfg, env.Secrets, nil, env.DB, env.Clock.Now, c20cEventLog{}, seams)
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	w.a = a
	w.mono.Store(int64(10 * time.Minute)) // past the start-up grace
	srv, err := web.New(a.webDeps())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	w.h = srv.Handler()

	hash, err := password.Hash(mrPassword, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.DB.CreateUser(ctx, store.NewUser{Name: mrPerson, Role: "admin", Hash: hash},
		store.Actor{Kind: store.ActorSetup, Name: "setup"}); err != nil {
		t.Fatalf("create user: %v", err)
	}

	// A steady destination.
	w.setMarker(mrMarker)
	e2eCSeedAdopted(t, env, o.dest, mrMarker)
	e2eCSeedGoodBackup(t, env, o.dest, e2eCFYCur)
	e2eCSeedGoodBackup(t, env, o.dest, e2eCFYPrev)
	if o.dest == "nas" {
		// The cloud is always a target of the year-end work; it is switched off here and has a good history.
		e2eCSeedAdopted(t, env, "cloud", mrMarker)
		w.seedFinal("cloud", e2eCFYCur)
		w.seedFinal("cloud", e2eCFYPrev)
	}
	w.rclone()
	// The workers run for the whole test, as in the service; the test only waits for them to be idle.
	runCtx, stop := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_ = a.Runner.Run(runCtx)
	}()
	t.Cleanup(func() {
		stop()
		<-runDone
	})
	// The first tick writes the floor of every schedule (the first sight), so the first night is a real one.
	if rep := a.Sched.Tick(ctx); rep.Skipped != "" || len(rep.Enqueued) != 0 {
		t.Fatalf("first tick = %+v, want nothing queued", rep)
	}
	return w
}

// ---- the fake destination -------------------------------------------------------------------------------------

func (w *mr) markerPath() string { return filepath.Join(w.state, "marker.json") }
func (w *mr) filesFlag() string  { return filepath.Join(w.state, "has_files") }

// setMarker puts a marker with this id on the fake destination.
func (w *mr) setMarker(id string) {
	b, _ := json.Marshal(target.MarkerInfo{MarkerID: id})
	if err := os.WriteFile(w.markerPath(), b, 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// emptyDestination makes the fake destination new and empty: no marker, no files.
func (w *mr) emptyDestination() {
	_ = os.Remove(w.markerPath())
	_ = os.Remove(w.filesFlag())
}

// rclone (re)writes the script of the fake rclone. extra rules go first (a fault); the rest is a destination
// whose files and marker are the files of the state directory, and a transfer that ends clean.
func (w *mr) rclone(extra ...testsupport.Rule) {
	w.t.Helper()
	listing := `[{"Name":"` + target.MarkerName + `","IsDir":false,"Size":40},{"Name":"a.txt","IsDir":false,"Size":1}]`
	rules := append([]testsupport.Rule{}, extra...)
	rules = append(rules,
		testsupport.Rule{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.1\n"},
		// the marker write: copy marker.json to the state directory
		testsupport.Rule{Cmd: "copyto", ArgsContain: []string{target.MarkerName}, Exit: 0, CopyArg1To: w.markerPath()},
		testsupport.Rule{Cmd: "lsjson", IfExists: w.markerPath(), Exit: 0, Stdout: listing},
		testsupport.Rule{Cmd: "lsjson", IfExists: w.filesFlag(), Exit: 0, Stdout: `[{"Name":"a.txt","IsDir":false,"Size":1}]`},
		testsupport.Rule{Cmd: "lsjson", Exit: 0, Stdout: `[]`},
		testsupport.Rule{Cmd: "cat", IfExists: w.markerPath(), Exit: 0, StdoutFile: w.markerPath()},
		testsupport.Rule{Cmd: "cat", Exit: 3, Stderr: "object not found"},
		testsupport.Rule{Cmd: "size", IfExists: w.markerPath(), Exit: 0, Stdout: `{"count":10,"bytes":1000}`},
		testsupport.Rule{Cmd: "size", Exit: 0, Stdout: `{"count":0,"bytes":0}`},
		testsupport.Rule{Cmd: "sync", Exit: 0, Log: []map[string]any{
			{"time": "2026-11-28T18:00:02+05:30", "level": "notice", "msg": "Transferred",
				"stats": map[string]any{"bytes": 0, "transfers": 0, "errors": 0}},
		}},
		testsupport.Rule{Exit: 0},
	)
	// The script file sits where c20cInstallFakeRclone put it; the first call installs it.
	if os.Getenv("AAM_FAKERCLONE_SCRIPT") == "" || w.script() == "" {
		w.installFake(rules)
		return
	}
	script := testsupport.Script{Rules: rules}.Write(w.t, filepath.Dir(w.script()))
	_ = os.Remove(script + ".state")
}

var mrScript string

func (w *mr) script() string { return mrScript }

func (w *mr) installFake(rules []testsupport.Rule) {
	w.t.Helper()
	c20cInstallFakeRclone(w.t, w.env, rules)
	mrScript = os.Getenv("AAM_FAKERCLONE_SCRIPT")
	w.t.Cleanup(func() { mrScript = "" })
}

// ---- the person at the dashboard --------------------------------------------------------------------------------

type mrReply struct {
	code   int
	body   string
	loc    string
	cookie *http.Cookie
}

func (w *mr) do(method, path string, form url.Values, cookie *http.Cookie) mrReply {
	w.t.Helper()
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, "https://"+mrHost+path, body)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, req)
	r := mrReply{code: rec.Code, body: rec.Body.String(), loc: rec.Header().Get("Location")}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "aam_s" && c.Value != "" {
			r.cookie = c
		}
	}
	return r
}

// login is a person typing the password: a fresh session at the clock of now.
func (w *mr) login() *http.Cookie {
	w.t.Helper()
	r := w.do(http.MethodPost, "/login", url.Values{"name": {mrPerson}, "password": {mrPassword}, "next": {"/status"}}, nil)
	if r.code != http.StatusSeeOther || r.cookie == nil {
		w.t.Fatalf("login = %d, no session: %.300s", r.code, r.body)
	}
	return r.cookie
}

// page is GET /status with a fresh login.
func (w *mr) page() string {
	w.t.Helper()
	r := w.do(http.MethodGet, "/status", nil, w.login())
	if r.code != http.StatusOK {
		w.t.Fatalf("GET /status = %d: %.300s", r.code, r.body)
	}
	return r.body
}

var (
	mrFormRe   = regexp.MustCompile(`(?s)<form\b([^>]*)>(.*?)</form>`)
	mrAttrRe   = regexp.MustCompile(`(\w+)="([^"]*)"`)
	mrInputRe  = regexp.MustCompile(`<input\b([^>]*)>`)
	mrButtonRe = regexp.MustCompile(`(?s)<button\b[^>]*>(.*?)</button>`)
	mrTagRe    = regexp.MustCompile(`<[^>]*>`)
	mrH1Re     = regexp.MustCompile(`(?s)<h1 id="hero-title">(.*?)</h1>`)
)

type mrForm struct {
	method, action, button string
	fields                 url.Values
}

func attrs(s string) map[string]string {
	m := map[string]string{}
	for _, x := range mrAttrRe.FindAllStringSubmatch(s, -1) {
		m[x[1]] = html.UnescapeString(x[2])
	}
	return m
}

// forms lists the forms of a page with their hidden fields and the text of their button.
func mrForms(page string) []mrForm {
	var out []mrForm
	for _, m := range mrFormRe.FindAllStringSubmatch(page, -1) {
		a := attrs(m[1])
		f := mrForm{method: strings.ToUpper(a["method"]), action: a["action"], fields: url.Values{}}
		if f.method == "" {
			f.method = http.MethodGet
		}
		for _, in := range mrInputRe.FindAllStringSubmatch(m[2], -1) {
			ia := attrs(in[1])
			if ia["name"] != "" && ia["type"] != "submit" {
				f.fields.Set(ia["name"], ia["value"])
			}
		}
		if b := mrButtonRe.FindStringSubmatch(m[2]); b != nil {
			f.button = strings.TrimSpace(html.UnescapeString(mrTagRe.ReplaceAllString(b[1], "")))
		}
		out = append(out, f)
	}
	return out
}

// headline is the text of the big answer at the top of the dashboard.
func (w *mr) headline() string {
	w.t.Helper()
	m := mrH1Re.FindStringSubmatch(w.page())
	if m == nil {
		w.t.Fatalf("no headline on the dashboard")
	}
	return strings.TrimSpace(html.UnescapeString(mrTagRe.ReplaceAllString(m[1], "")))
}

var mrOpenRe = regexp.MustCompile(`href="(/status\?open=[^"#]+)`)

// forms lists the forms of the dashboard, and of every item the dashboard shows folded ("Show" opens the item on
// its own page, as in the browser).
func (w *mr) forms(cookie *http.Cookie) []mrForm {
	w.t.Helper()
	page := w.do(http.MethodGet, "/status", nil, cookie)
	if page.code != http.StatusOK {
		w.t.Fatalf("GET /status = %d: %.300s", page.code, page.body)
	}
	out := mrForms(page.body)
	seen := map[string]bool{}
	for _, m := range mrOpenRe.FindAllStringSubmatch(page.body, -1) {
		link := html.UnescapeString(m[1])
		if seen[link] {
			continue
		}
		seen[link] = true
		r := w.do(http.MethodGet, link, nil, cookie)
		if r.code != http.StatusOK {
			w.t.Fatalf("GET %s = %d", link, r.code)
		}
		out = append(out, mrForms(r.body)...)
	}
	return out
}

// buttons lists the labels of the buttons the person can reach on the dashboard.
func (w *mr) buttons() []string {
	var out []string
	for _, f := range w.forms(w.login()) {
		if f.button != "" {
			out = append(out, f.button)
		}
	}
	return out
}

func (w *mr) hasButton(label string) bool {
	for _, b := range w.buttons() {
		if b == label {
			return true
		}
	}
	return false
}

// press is a person pressing the button with this label for this destination on the dashboard. A decision button
// goes through the confirm page, as in the browser; its confirm button is pressed too. The session is a fresh
// login at the clock of now. It returns the last answer.
func (w *mr) press(label, tgt string) mrReply {
	w.t.Helper()
	cookie := w.login()
	var form *mrForm
	all := w.forms(cookie)
	for _, f := range all {
		f := f
		if f.button == label && (tgt == "" || f.fields.Get("target") == tgt || f.fields.Get("target") == "") {
			form = &f
			break
		}
	}
	if form == nil {
		w.t.Fatalf("no button %q for %q on the dashboard; buttons: %v", label, tgt, w.buttons())
	}
	return w.submit(*form, cookie)
}

func (w *mr) submit(f mrForm, cookie *http.Cookie) mrReply {
	w.t.Helper()
	if f.method == http.MethodGet {
		r := w.do(http.MethodGet, f.action+"?"+f.fields.Encode(), nil, cookie)
		if r.code != http.StatusOK {
			w.t.Fatalf("GET %s = %d: %.300s", f.action, r.code, r.body)
		}
		for _, cf := range mrForms(r.body) {
			if cf.method == http.MethodPost && cf.action != "/logout" {
				return w.submit(cf, cookie)
			}
		}
		w.t.Fatalf("the page of %s has no form to confirm", f.action)
	}
	return w.do(http.MethodPost, f.action, f.fields, cookie)
}

// post sends a form as the person (fresh login).
func (w *mr) post(path string, form url.Values) mrReply {
	w.t.Helper()
	return w.do(http.MethodPost, path, form, w.login())
}

// ---- time and runs ----------------------------------------------------------------------------------------------

func (w *mr) advance(d time.Duration) {
	w.env.Clock.Advance(d)
	w.mono.Add(int64(d))
	if w.a != nil {
		w.a.Runner.Wake() // the workers sleep by the real clock; a retry that has become due must be seen
	}
}

// nextNight moves the clock to 01:02 IST of the next night after now.
func (w *mr) nextNight() {
	now := w.env.Clock.Now().In(buildinfo.IST())
	n := time.Date(now.Year(), now.Month(), now.Day(), 1, 2, 0, 0, buildinfo.IST())
	if !n.After(now) {
		n = n.AddDate(0, 0, 1)
	}
	w.advance(n.Sub(now))
}

// tickAt moves the clock to the next time the day has this hour and minute (IST), ticks the scheduler once and waits
// for the workers.
func (w *mr) tickAt(hour, min int) {
	w.t.Helper()
	now := w.env.Clock.Now().In(buildinfo.IST())
	n := time.Date(now.Year(), now.Month(), now.Day(), hour, min, 0, 0, buildinfo.IST())
	if !n.After(now) {
		n = n.AddDate(0, 0, 1)
	}
	w.advance(n.Sub(now))
	rep := w.a.Sched.Tick(context.Background())
	if rep.Skipped != "" {
		w.t.Fatalf("scheduler tick skipped: %+v", rep)
	}
	for _, e := range rep.Errors {
		w.t.Errorf("scheduler error: %v", e)
	}
	w.idle()
}

// morning is the daily maintenance at 05:00 that follows the night (FY deadline handling and the rest).
func (w *mr) morning() { w.t.Helper(); w.tickAt(5, 2) }

// idle waits until no row is QUEUED or RUNNING and every FAILED or BLOCKED row is handled by the notifier (the
// workers keep running), then flushes the notifier as the light worker does, and waits again.
func (w *mr) idle() {
	w.t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(e2eCRunBudget)
	settled := func() bool {
		runs, err := w.env.DB.ListRuns(ctx, store.RunFilter{Limit: 500})
		if err != nil {
			w.t.Fatal(err)
		}
		for _, r := range runs {
			if r.Status == string(status.Running) {
				return false
			}
			// A retry waits for its time (not_before) and is not work to wait for.
			if r.Status == string(status.Queued) && (r.NotBefore == nil || !r.NotBefore.After(w.env.Clock.Now())) {
				return false
			}
			if notify.NeedsAlertRecord(r.Status) && !strings.Contains(r.DetailJSON, `"notified":true`) {
				return false
			}
		}
		return true
	}
	wait := func() {
		for !settled() {
			if time.Now().After(deadline) {
				e2eCDumpRuns(w.t, w.env)
				w.t.Fatalf("the rows are not done after %s: %s", e2eCRunBudget, w.dump())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	wait()
	w.still()
	if err := w.a.Notify.Flush(ctx); err != nil {
		w.t.Fatalf("flush: %v", err)
	}
	wait()
	w.still()
}

// still waits until nothing the app writes changes for a moment: the rows, the incidents and the mails. A row is
// terminal a little before the notifier has closed its incidents and sent the mails (the runner calls it after the
// write), and the test must not look, or flush, in between.
func (w *mr) still() {
	w.t.Helper()
	ctx := context.Background()
	print := func() string {
		var b strings.Builder
		runs, _ := w.env.DB.ListRuns(ctx, store.RunFilter{Limit: 500})
		for _, r := range runs {
			fmt.Fprintf(&b, "%d%s%s;", r.ID, r.Status, r.DetailJSON)
		}
		incs, _ := w.env.DB.IncidentsSince(ctx, time.Time{})
		for _, i := range incs {
			fmt.Fprintf(&b, "%s%v%d;", i.Key, i.ClosedAt, i.Sends)
		}
		fmt.Fprintf(&b, "%d", len(w.sink.Mails()))
		return b.String()
	}
	last, since := print(), time.Now()
	for time.Since(since) < 400*time.Millisecond {
		time.Sleep(20 * time.Millisecond)
		if cur := print(); cur != last {
			last, since = cur, time.Now()
		}
	}
}

// night is one scheduled night: the clock goes to the next due time, the scheduler ticks (it queues the backup),
// the workers run, and the notifier flushes. It returns the backup rows the tick queued.
func (w *mr) night() []store.Run {
	w.t.Helper()
	w.nextNight()
	rep := w.a.Sched.Tick(context.Background())
	if rep.Skipped != "" {
		w.t.Fatalf("scheduler tick skipped: %+v", rep)
	}
	w.t.Logf("tick at %s: enqueued=%+v gaps=%+v", w.env.Clock.Now().In(buildinfo.IST()).Format("2006-01-02 15:04"), rep.Enqueued, rep.GapRows)
	for _, e := range rep.Errors {
		w.t.Errorf("scheduler error: %v", e)
	}
	var ids []int64
	for _, o := range rep.Enqueued {
		if o.Job == "backup" {
			ids = append(ids, o.RowIDs...)
		}
	}
	w.idle()
	return w.rowsOf(ids)
}

func (w *mr) rowsOf(ids []int64) []store.Run {
	w.t.Helper()
	var out []store.Run
	for _, id := range ids {
		r, err := w.env.DB.GetRun(context.Background(), id)
		if err != nil {
			w.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// backups lists the backup rows of the destination, oldest first, without the seeded ones (trigger "schedule").
func (w *mr) backups() []store.Run {
	w.t.Helper()
	job := "backup"
	runs, err := w.env.DB.ListRuns(context.Background(), store.RunFilter{Job: &job, Limit: 200})
	if err != nil {
		w.t.Fatal(err)
	}
	var out []store.Run
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Target == w.dest && runs[i].AppVersion != "test" {
			out = append(out, runs[i])
		}
	}
	return out
}

// last is the newest backup row (of fyName when given) the app itself made.
func (w *mr) last(fyName string) store.Run {
	w.t.Helper()
	bs := w.backups()
	for i := len(bs) - 1; i >= 0; i-- {
		if fyName == "" || bs[i].FY == fyName {
			return bs[i]
		}
	}
	w.t.Fatalf("no backup row of %q; rows: %s", fyName, w.dump())
	return store.Run{}
}

func (w *mr) dump() string {
	runs, _ := w.env.DB.ListRuns(context.Background(), store.RunFilter{Limit: 100})
	var b strings.Builder
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		fmt.Fprintf(&b, "\n  #%d %s %s %s pass%d %s reason=%s fault=%s mode=%s", r.ID, r.Job, r.Target, r.FY, r.PassOrder, r.Status,
			sp(r.StatusReason), sp(r.FaultCode), sp(r.Mode))
	}
	return b.String()
}

func sp(s *string) string {
	if s == nil {
		return "-"
	}
	return *s
}

// ---- incidents, mails, audit -------------------------------------------------------------------------------------

// incidents lists the incidents of a fault code, open or closed.
func (w *mr) incidents(code string) []store.Incident {
	w.t.Helper()
	all, err := w.env.DB.IncidentsSince(context.Background(), time.Time{})
	if err != nil {
		w.t.Fatal(err)
	}
	var out []store.Incident
	for _, i := range all {
		if i.FaultCode == code {
			out = append(out, i)
		}
	}
	return out
}

// open lists the open incidents of a fault code.
func (w *mr) open(code string) []store.Incident {
	var out []store.Incident
	for _, i := range w.incidents(code) {
		if i.ClosedAt == nil {
			out = append(out, i)
		}
	}
	return out
}

// mails lists the captured mails whose subject has all the words.
func (w *mr) mails(words ...string) []smtpsink.Mail {
	var out []smtpsink.Mail
	for _, m := range w.sink.Mails() {
		ok := true
		for _, x := range words {
			ok = ok && strings.Contains(m.Subject, x)
		}
		if ok {
			out = append(out, m)
		}
	}
	return out
}

// subjects lists the subjects of all captured mails (for failure messages).
func (w *mr) subjects() []string {
	var out []string
	for _, m := range w.sink.Mails() {
		out = append(out, m.Subject)
	}
	return out
}

// fixed lists the Fixed (RESOLVED) mails.
func (w *mr) fixed() []smtpsink.Mail { return w.mails("RESOLVED") }

// audited returns the audit entries of an action, oldest first.
func (w *mr) audited(action string) []store.AuditEvent {
	w.t.Helper()
	ev, err := w.env.DB.AuditForPeriod(context.Background(), w.env.Clock.Now().Add(-400*24*time.Hour), w.env.Clock.Now().Add(24*time.Hour))
	if err != nil {
		w.t.Fatal(err)
	}
	var out []store.AuditEvent
	for _, e := range ev {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

// decisions lists the decision rows of a kind.
func (w *mr) decision(kind string) []store.Decision {
	w.t.Helper()
	all, err := w.env.DB.ListDecisionsSince(context.Background(), time.Time{})
	if err != nil {
		w.t.Fatal(err)
	}
	var out []store.Decision
	for _, d := range all {
		if d.Kind == kind {
			out = append(out, d)
		}
	}
	return out
}

var _ = runner.KindAdoptTarget

// calls lists every rclone call so far, each as one line of its arguments.
func (w *mr) calls() []string {
	var out []string
	for _, c := range testsupport.Calls(w.t, os.Getenv("AAM_FAKERCLONE_CALLS")) {
		out = append(out, strings.Join(c.Argv, " "))
	}
	return out
}

// callsWith lists the rclone calls whose arguments have all the words.
func (w *mr) callsWith(words ...string) []string {
	var out []string
	for _, c := range w.calls() {
		ok := true
		for _, x := range words {
			ok = ok && strings.Contains(c, x)
		}
		if ok {
			out = append(out, c)
		}
	}
	return out
}

// setting reads a stored setting.
func (w *mr) setting(key string) string {
	w.t.Helper()
	v, _, err := w.env.DB.GetSetting(context.Background(), key)
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

// seedFinal is e2eCSeedGoodBackup with a clean full comparison of the year in the detail, so the year-end work
// may retire the year on it (P84, P186).
func (w *mr) seedFinal(targetName, fyName string) {
	w.t.Helper()
	ctx := context.Background()
	now := w.env.Clock.Now()
	err := w.env.DB.Write(ctx, func(tx *store.Tx) error {
		id, err := tx.InsertRun(ctx, store.NewRun{
			Job: "backup", Target: targetName, FY: fyName, Trigger: "schedule",
			ScheduledFor: now, Status: "QUEUED", AppVersion: "test", DetailJSON: "{}",
		})
		if err != nil {
			return err
		}
		if err := tx.MarkRunning(ctx, id, store.RunStart{StartedAt: now, BootID: "boot-test", PID: 1, RunDir: ""}); err != nil {
			return err
		}
		if err := tx.StartTransfer(ctx, id, now); err != nil {
			return err
		}
		if err := tx.SetMode(ctx, id, "SYNC", nil); err != nil {
			return err
		}
		return tx.Finish(ctx, id, store.Terminal{Status: "SUCCESS", EndedAt: now,
			DetailPatch: `{"deletes_held": false, "full_check": {"ran": true, "result": "` + verify.FullVerified + `"}}`})
	})
	if err != nil {
		w.t.Fatalf("seed final backup %s/%s: %v", targetName, fyName, err)
	}
}

// mrText is the text of a page without its tags, on one line.
func mrText(page string) string {
	return strings.Join(strings.Fields(html.UnescapeString(mrTagRe.ReplaceAllString(page, " "))), " ")
}

func (w *mr) nasPassword() string {
	if v, ok := w.nasPw.Load().(string); ok {
		return v
	}
	return e2eCNASPass
}

// changeNASPassword is the NAS admin changing the password of the backup user on the NAS.
func (w *mr) changeNASPassword(pw string) { w.nasPw.Store(pw) }
