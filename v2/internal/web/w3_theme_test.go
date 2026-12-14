package web

// W3: the colour theme choice and the shared header.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// w3Get is a GET of path with the session cookie and extra cookies.
func w3Get(t *testing.T, e *shE, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "https://"+srvHost+path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	return rec
}

func w3Env(t *testing.T) *shE {
	t.Helper()
	cfg, _ := hstConfig(t, "fy", true)
	e := shEnv(t, cfg, srvNow, nil)
	seedUser(t, e.env.DB, "Admin", roleAdmin, shHash(t, shAdminPW))
	return e
}

func TestW3ThemeCookieSetsDataTheme(t *testing.T) {
	e := w3Env(t)
	admin := shAdminCookie(t, e)
	for _, page := range []string{"/account", "/status", "/runs", "/nosuchpage-for-admin"} {
		for _, theme := range []string{"dark", "light"} {
			rec := w3Get(t, e, page, admin, &http.Cookie{Name: themeCookieName, Value: theme})
			if want := `<html lang="en" data-theme="` + theme + `">`; !strings.Contains(rec.Body.String(), want) {
				t.Errorf("%s with theme %s: no %s", page, theme, want)
			}
		}
		rec := w3Get(t, e, page, admin)
		if strings.Contains(rec.Body.String(), "data-theme") {
			t.Errorf("%s without a cookie has data-theme", page)
		}
		rec = w3Get(t, e, page, admin, &http.Cookie{Name: themeCookieName, Value: "<script>"})
		if strings.Contains(rec.Body.String(), "data-theme") {
			t.Errorf("%s with a bad cookie value has data-theme", page)
		}
	}
	// The login page too.
	rec := w3Get(t, e, "/login", &http.Cookie{Name: themeCookieName, Value: "dark"})
	if !strings.Contains(rec.Body.String(), `data-theme="dark"`) {
		t.Error("the login page ignores the theme cookie")
	}
}

func TestW3ThemePostSavesCookie(t *testing.T) {
	e := w3Env(t)
	admin := shAdminCookie(t, e)
	rec := shDo(t, e, admin, http.MethodPost, "/account/theme", url.Values{"theme": {"dark"}})
	shWantLoc(t, rec, "/account?done=theme")
	var got string
	for _, c := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(c, themeCookieName+"=dark") {
			got = c
		}
	}
	for _, want := range []string{"HttpOnly", "SameSite=Lax", "Secure", "Path=/", "Max-Age=31536000"} {
		if !strings.Contains(got, want) {
			t.Errorf("theme cookie %q lacks %s", got, want)
		}
	}
	rec = shDo(t, e, admin, http.MethodPost, "/account/theme", url.Values{"theme": {"system"}})
	if c := strings.Join(rec.Header().Values("Set-Cookie"), ";"); !strings.Contains(c, themeCookieName+"=;") && !strings.Contains(c, "Max-Age=0") {
		t.Errorf("system must clear the cookie: %q", c)
	}
	// The account page shows the choice and the three radios.
	page := w3Get(t, e, "/account", admin, &http.Cookie{Name: themeCookieName, Value: "dark"}).Body.String()
	for _, want := range []string{"Appearance", "Same As This Computer", `value="dark" checked`} {
		if !strings.Contains(page, want) {
			t.Errorf("account page lacks %q", want)
		}
	}
}

func TestW3HeaderNameAndMenu(t *testing.T) {
	e := w3Env(t)
	body := w3Get(t, e, "/runs", shAdminCookie(t, e)).Body.String()
	if strings.Contains(body, `role-badge`) {
		t.Error(`the name "Admin" equals the role: the badge must not repeat it`)
	}
	order := []string{">Dashboard<", ">Backup History<", ">Restore<", ">Settings<", ">Users<", ">Audit Trail<"}
	last := -1
	for _, o := range order {
		i := strings.Index(body, o)
		if i <= last {
			t.Errorf("menu item %s is missing or out of order", o)
		}
		last = i
	}
	if !strings.Contains(body, `<body class="ui2">`) {
		t.Error("pages other than the Dashboard carry body.ui2")
	}
	if strings.Contains(w3Get(t, e, "/status", shAdminCookie(t, e)).Body.String(), "ui2") {
		t.Error("the Dashboard must not carry body.ui2")
	}
}

// hstGetAdmin is hstGet for the Admin (fresh login).
func hstGetAdmin(t *testing.T, e *srvEnv, path string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, srvReq{method: http.MethodGet, path: path, sess: srvSessFresh})
}

func TestW3ConfirmWordsPerKind(t *testing.T) {
	for _, c := range []struct {
		f        decisionForm
		empty    bool
		head, bt string
	}{
		{decisionForm{Kind: "extend_final", Target: "nas", FY: "FY25-26"}, false, "Try The Final Backup Of FY25-26 For 7 More Days?", "Try For 7 More Days"},
		{decisionForm{Kind: "retire_folder", Target: "nas", FY: "FY25-26"}, false, "Stop Backing Up FY25-26 On The NAS?", "Stop Backing Up FY25-26"},
		{decisionForm{Kind: "adopt_target", Target: "cloud"}, true, "Use The Empty Cloud As The Backup Destination?", "Use This Destination"},
		{decisionForm{Kind: "adopt_target", Target: "cloud"}, false, "Use The Cloud As The Backup Destination?", "Use This Destination"},
		{decisionForm{Kind: "close_off_faults", Target: "nas"}, false, "Close These Problems Of The NAS?", "Close These Problems"},
	} {
		h, b := confirmWords(c.f, c.empty)
		if h != c.head || b != c.bt {
			t.Errorf("%+v: got %q / %q, want %q / %q", c.f, h, b, c.head, c.bt)
		}
	}
}

func TestW3DoneMessagesNameTargetAndFY(t *testing.T) {
	for _, c := range []struct{ done, target, fy, want string }{
		{"run_now", "nas", "", "AAM Backup put the backup to the NAS in the queue. It starts in about 1 minute, or after the backup that runs now ends. Backup History shows the result."},
		{"verify_now", "cloud", "", "AAM Backup put the weekly check of the cloud in the queue. It starts in about 1 minute, or after the backup that runs now ends."},
		{"extend_final", "nas", "FY25-26", "Saved. AAM Backup backs up FY25-26 on the NAS for 7 more days."},
		{"retire_folder", "cloud", "FY25-26", "Saved. AAM Backup no longer backs up FY25-26 on the cloud. The backup is kept."},
		{"adopt_target", "cloud", "", "Saved. AAM Backup uses the cloud as the backup destination from the next backup."},
		{"run_now", "", "", "AAM Backup put the backup in the queue. It starts in about 1 minute, or after the backup that runs now ends. Backup History shows the result."},
		{"extend_final", "", "", "Saved. AAM Backup backs up this year for 7 more days."},
		{"nonsense", "nas", "", ""},
	} {
		if got := DoneMessageFor(c.done, c.target, c.fy); got != c.want {
			t.Errorf("DoneMessageFor(%q,%q,%q) = %q, want %q", c.done, c.target, c.fy, got, c.want)
		}
	}
}

func TestW3DoneBannerOnDashboard(t *testing.T) {
	e := w3Env(t)
	admin := shAdminCookie(t, e)
	body := w3Get(t, e, "/status?done=run_now&target=nas", admin).Body.String()
	if !strings.Contains(body, "AAM Backup put the backup to the NAS in the queue. It starts in about 1 minute, or after the backup that runs now ends. Backup History shows the result.") {
		t.Error("the Dashboard line does not name the destination")
	}
	body = w3Get(t, e, "/status?done=run_now&target=evil%3Cb%3E", admin).Body.String()
	if strings.Contains(body, "evil") || !strings.Contains(body, "AAM Backup put the backup in the queue.") {
		t.Error("an unknown destination must be ignored")
	}
}

func TestW3NotFoundHeader(t *testing.T) {
	e := w3Env(t)
	rec := w3Get(t, e, "/nosuchpage", shAdminCookie(t, e))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `href="/runs"`) || !strings.Contains(rec.Body.String(), "Page Not Found") {
		t.Errorf("a logged-in 404 must show the menu: %d", rec.Code)
	}
	rec = w3Get(t, e, "/nosuchpage")
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), `href="/runs"`) {
		t.Errorf("an anonymous 404 must not show the menu: %d", rec.Code)
	}
	rec = w3Get(t, e, "/nosuchpage", &http.Cookie{Name: sessionCookieName, Value: "junk"})
	if len(rec.Result().Cookies()) != 0 {
		t.Error("a 404 must not touch the session cookie")
	}
}
