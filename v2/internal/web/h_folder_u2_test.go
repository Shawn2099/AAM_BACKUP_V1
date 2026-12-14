package web

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/setup"
	"aam/internal/testsupport/tempenv"
	"aam/internal/winsys"
)

func TestU2_CleanFolderPath(t *testing.T) {
	cases := []struct{ in, want string }{
		{`D:\Data`, `D:\Data`},
		{`d:\Data\`, `D:\Data`},
		{`C:\`, `C:\`},
		{`C:/Users/a b`, `C:\Users\a b`},
		{`  E:\x\y  `, `E:\x\y`},
		// refused
		{``, ""},
		{`\\server\share`, ""},
		{`//server/share`, ""},
		{`\\?\C:\x`, ""},
		{`\\.\C:`, ""},
		{`C:`, ""},
		{`C:Data`, ""},
		{`Data`, ""},
		{`..\x`, ""},
		{`C:\a\..\b`, ""},
		{`C:\..`, ""},
		{`C:\a\.\b`, ""},
		{`C:\a:stream`, ""},
		{`C:\a*`, ""},
		{`1:\a`, ""},
		{"C:\\a\x00b", ""},
	}
	for _, c := range cases {
		got, err := cleanFolderPath(c.in)
		if c.want == "" {
			if err == nil {
				t.Errorf("cleanFolderPath(%q) = %q, want refusal", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("cleanFolderPath(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

func TestU2_ParentFolder(t *testing.T) {
	for in, want := range map[string]string{`C:\`: "", `C:\a`: "", `C:\a\b`: `C:\a`, `D:\a\b\c`: `D:\a\b`} {
		if got := parentFolder(in); got != want {
			t.Errorf("parentFolder(%q) = %q, want %q", in, got, want)
		}
	}
}

type u2E struct {
	*hdE
	checkCalls, mailCalls atomic.Int32
	results               []setup.CheckResult
}

func u2Env(t *testing.T) *u2E {
	t.Helper()
	now := srvNow
	cfgTOML, _ := hstConfig(t, "fy", false)
	env := tempenv.New(t, tempenv.Options{Now: now, ConfigTOML: cfgTOML})
	if err := env.Secrets.Create(); err != nil {
		t.Fatal(err)
	}
	key, err := env.Secrets.SessionKey()
	if err != nil {
		t.Fatal(err)
	}
	logger, logs := tlsLogger()
	e := &u2E{results: []setup.CheckResult{{ID: "nas", State: setup.CheckPass, Message: "NAS ok"}}}
	d := ServerDeps{
		Paths: env.Paths, Store: env.DB, Secrets: env.Secrets,
		Config:       func() *config.Config { return env.Config },
		SetConfig:    func(*config.Config) { t.Error("SetConfig called: a check or browse saved the config") },
		CheckNow:     func(context.Context) []setup.CheckResult { e.checkCalls.Add(1); return e.results },
		SendTestMail: func(context.Context) []setup.CheckResult { e.mailCalls.Add(1); return e.results },
		Now:          func() time.Time { return now }, Log: logger, Rand: rand.Reader,
	}
	srv, err := newServer(d, routeTable(d))
	if err != nil {
		t.Fatal(err)
	}
	e.hdE = &hdE{srvEnv: &srvEnv{env: env, srv: srv, key: key, logs: logs}, now: now}
	e.ready(t)
	return e
}

func (e *u2E) get(t *testing.T, s hdSess, path string) *httptest.ResponseRecorder {
	return hdDo(t, e.hdE, s, http.MethodGet, path, nil, "")
}

func (e *u2E) post(t *testing.T, s hdSess, path string) *httptest.ResponseRecorder {
	return hdDo(t, e.hdE, s, http.MethodPost, path, hdFormHdr, "")
}

func u2FakeFolder(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("drive-letter paths")
	}
	root := t.TempDir()
	for _, n := range []string{"Beta", "alpha", "$RECYCLE.BIN"} {
		if err := os.Mkdir(filepath.Join(root, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "secret-file.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestU2_FolderBrowserListsFoldersOnly(t *testing.T) {
	root := u2FakeFolder(t)
	e := u2Env(t)
	rec := e.get(t, hdAdmin, "/settings/folder?p="+url.QueryEscape(root))
	if rec.Code != 200 {
		t.Fatalf("code %d: %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	if strings.Contains(body, "secret-file.txt") || strings.Contains(body, "RECYCLE") {
		t.Errorf("files or system folders listed:\n%s", body)
	}
	a, b := strings.Index(body, ">alpha<"), strings.Index(body, ">Beta<")
	if a < 0 || b < 0 || a > b {
		t.Errorf("folders missing or not sorted (alpha %d, Beta %d)", a, b)
	}
	if !strings.Contains(body, `name="use_source"`) || !strings.Contains(body, `action="/settings"`) {
		t.Errorf("no Use This Folder form to /settings")
	}
}

func TestU2_FolderBrowserDrives(t *testing.T) {
	e := u2Env(t)
	old := listDrives
	listDrives = func() ([]winsys.Drive, error) {
		return []winsys.Drive{{Root: `C:\`, Kind: "fixed"}, {Root: `Z:\`, Kind: "network"}}, nil
	}
	defer func() { listDrives = old }()
	body := e.get(t, hdAdmin, "/settings/folder").Body.String()
	for _, w := range []string{"C:\\", "Z:\\", "/settings/folder?p=Z%3A%5C"} {
		if !strings.Contains(body, w) {
			t.Errorf("drive list lacks %q:\n%s", w, body)
		}
	}
}

func TestU2_FolderBrowserRefusesBadPaths(t *testing.T) {
	e := u2Env(t)
	old := readFolder
	readFolder = func(string) ([]os.DirEntry, error) { t.Error("a refused path was read"); return nil, nil }
	defer func() { readFolder = old }()
	for _, p := range []string{`\\server\share`, `C:\a\..\b`, `..\x`, `relative`, `C:`, `//h/s`} {
		rec := e.get(t, hdAdmin, "/settings/folder?p="+url.QueryEscape(p))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("p=%q: code %d, want 400", p, rec.Code)
		}
	}
}

func TestU2_AdminOnly(t *testing.T) {
	e := u2Env(t)
	routes := []struct{ method, path string }{
		{http.MethodGet, "/settings/folder"},
		{http.MethodPost, "/settings/check"},
		{http.MethodPost, "/settings/testmail"},
	}
	for _, r := range routes {
		for _, c := range []struct {
			name string
			s    hdSess
			want int
		}{{"viewer", hdViewer, 403}, {"none", hdNone, 303}, {"stale", hdStale, 303}} {
			var rec *httptest.ResponseRecorder
			if r.method == http.MethodGet {
				rec = e.get(t, c.s, r.path)
			} else {
				rec = e.post(t, c.s, r.path)
			}
			if rec.Code != c.want {
				t.Errorf("%s %s as %s: code %d, want %d", r.method, r.path, c.name, rec.Code, c.want)
			}
		}
	}
	if e.checkCalls.Load()+e.mailCalls.Load() != 0 {
		t.Errorf("a refused request ran a check")
	}
}

func TestU2_ButtonsCallFakesAndSaveNothing(t *testing.T) {
	e := u2Env(t)
	e.results = []setup.CheckResult{
		{ID: "nas", State: setup.CheckFail, Message: "no <b>share</b>", Fix: "check the cable"},
		{ID: "gcs", State: setup.CheckPass, Message: "bucket ok"},
	}
	before := u2ConfigBytes(t, e)
	rec := e.post(t, hdAdmin, "/settings/check")
	if rec.Code != 200 || e.checkCalls.Load() != 1 || e.mailCalls.Load() != 0 {
		t.Fatalf("check: code %d, check calls %d, mail calls %d", rec.Code, e.checkCalls.Load(), e.mailCalls.Load())
	}
	body := rec.Body.String()
	for _, w := range []string{"Failed", "Passed", "NAS", "Cloud", "check the cable", "bucket ok", "no &lt;b&gt;share&lt;/b&gt;"} {
		if !strings.Contains(body, w) {
			t.Errorf("result page lacks %q", w)
		}
	}
	rec = e.post(t, hdAdmin, "/settings/testmail")
	if rec.Code != 200 || e.mailCalls.Load() != 1 || e.checkCalls.Load() != 1 {
		t.Fatalf("testmail: code %d, calls %d/%d", rec.Code, e.checkCalls.Load(), e.mailCalls.Load())
	}
	if after := u2ConfigBytes(t, e); after != before {
		t.Errorf("config file changed")
	}
}

func u2ConfigBytes(t *testing.T, e *u2E) string {
	t.Helper()
	b, err := os.ReadFile(e.env.Paths.Config())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestU2_ButtonsHaveALimitAndOneAtATime(t *testing.T) {
	e := u2Env(t)
	old := checkLimit
	checkLimit = 50 * time.Millisecond
	defer func() { checkLimit = old }()
	// A check that waits for its context: the page must still answer.
	ctxSeen := make(chan error, 1)
	run := func(ctx context.Context) []setup.CheckResult {
		<-ctx.Done()
		ctxSeen <- ctx.Err()
		return nil
	}
	h := checkHandler(ServerDeps{Config: func() *config.Config { return e.env.Config }}, "x", "X", 0, run)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/settings/check", nil))
	if err := <-ctxSeen; err == nil {
		t.Fatal("no deadline on the check context")
	}
	// Busy: a second press while one runs is refused with 409 and runs nothing.
	checkBusy.Lock()
	rec = e.post(t, hdAdmin, "/settings/check")
	checkBusy.Unlock()
	if rec.Code != http.StatusConflict || e.checkCalls.Load() != 0 {
		t.Errorf("busy: code %d, calls %d", rec.Code, e.checkCalls.Load())
	}
}

func TestU2_SettingsUseSourcePrefillsButSavesNothing(t *testing.T) {
	root := u2FakeFolder(t)
	e := u2Env(t)
	rec := e.get(t, hdAdmin, "/settings?use_source="+url.QueryEscape(root))
	body := rec.Body.String()
	if rec.Code != 200 || !shInputRe("source.path", root).MatchString(body) || !strings.Contains(body, "Press &#34;Save Settings&#34;") {
		t.Fatalf("source not prefilled (code %d):\n%s", rec.Code, body)
	}
	if !strings.Contains(body, `href="/settings/folder"`) {
		t.Errorf("no Browse link on the settings page")
	}
	if e.env.Config.Source.Path == root {
		t.Errorf("config changed by a prefill")
	}
	for _, bad := range []string{`\\srv\share`, `C:\x\..\y`, filepath.Join(root, "nope")} {
		rec = e.get(t, hdAdmin, "/settings?use_source="+url.QueryEscape(bad))
		b := rec.Body.String()
		if !strings.Contains(b, "AAM Backup did not use the folder") || shInputRe("source.path", bad).MatchString(b) {
			t.Errorf("bad folder %q was not refused:\n%s", bad, b)
		}
	}
}
