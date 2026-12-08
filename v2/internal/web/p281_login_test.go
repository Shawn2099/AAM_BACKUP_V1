package web

// P281: login with name and password, the upgrade path, a password that must be changed, and the audit rows of
// logins.

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"aam/internal/store"
)

func p281Audit(t *testing.T, db *store.DB, action string) []store.AuditEvent {
	t.Helper()
	all, err := db.ListAudit(context.Background(), store.AuditFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var out []store.AuditEvent
	for _, e := range all {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

// An upgraded server has only the settings hashes of the old program. After the reconcile of the start, "Admin"
// and "User" log in with the old passwords, and the login page says so while they keep these names.
func TestP281_UpgradedSharedLoginsLogIn(t *testing.T) {
	e, d := newLoginDeps(t)
	srv, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	e.srv = srv
	admin, viewer := loginPHCs(t)
	e.setSetting(t, store.KeyAdminHash, admin)
	e.setSetting(t, store.KeyViewerHash, viewer)
	if _, err := e.env.DB.ReconcileSharedLogins(context.Background()); err != nil {
		t.Fatal(err)
	}
	const hint = "log in with the name Admin or User and your old password."
	if body := loginDo(t, e, http.MethodGet, "/login", "", nil, nil).Body.String(); strings.Contains(body, hint) != upgradeHint(context.Background(), e.env.DB) {
		t.Error("the hint on the page does not match the accounts")
	}
	for name, pw := range map[string]string{"admin": loginAdminPW, " User ": loginViewerPW} {
		form := url.Values{"name": {name}, "password": {pw}}
		rec := loginDo(t, e, http.MethodPost, "/login", form.Encode(), nil, nil)
		if rec.Code != http.StatusSeeOther {
			t.Errorf("%q: status = %d, want 303", name, rec.Code)
		}
	}
}

func TestP281_LoginPageSaysWhy(t *testing.T) {
	h := newLoginHarness(t)
	for q, want := range map[string]string{
		"?why=ended":             "Your session ended. Log in again.",
		"?why=notdone":           "AAM Backup did not do the action. Log in. Then try again.",
		"?done=password_changed": "AAM Backup changed the password. Log in again.",
	} {
		if body := h.req(t, http.MethodGet, "/login"+q, "", nil, nil).Body.String(); !strings.Contains(body, want) {
			t.Errorf("%s: page lacks %q", q, want)
		}
	}
	body := h.req(t, http.MethodGet, "/login?why=%3Cb%3E", "", nil, nil).Body.String()
	if strings.Contains(body, "<b>") || strings.Contains(body, "log in with the name Admin or User") {
		t.Error("an unknown why gives text, or accounts that were not upgraded show the upgrade hint")
	}
}

// A new or reset password must be changed first: every page leads to the Account page, no action is done, and
// after the change the person can log in and use the dashboard.
func TestP281_MustChangePassword(t *testing.T) {
	e := newSrvEnv(t, srvProbeRoutes()).ready(t)
	u := seedUser(t, e.env.DB, "User", roleViewer, srvUserHash)
	if err := e.env.DB.SetUserPassword(context.Background(), u.ID, "fake$temp", true, tstSetup); err != nil {
		t.Fatal(err)
	}
	for _, r := range srvSpecRoutes() {
		if r.Access == accessPublic {
			continue
		}
		method, path := srvConcrete(r.Pattern)
		rec := e.do(t, srvReq{method: method, path: path, sess: srvSessViewer})
		want := srvReached
		switch {
		case r.Access == accessAccount && r.Pattern == "POST /logout":
			want = srvRedirect("/login")
		case r.Access == accessAccount:
		case method == http.MethodGet:
			want = srvRedirect("/account")
		default:
			want = srvRedirect("/account?why=notdone")
		}
		t.Run(r.Pattern, func(t *testing.T) { srvCheckCell(t, rec, want, method, path) })
	}
	if e.runner.calls != 0 || e.restarts != 0 {
		t.Errorf("an action was done: enqueue %d, restart %d", e.runner.calls, e.restarts)
	}
}

// Logins and logouts are in the audit log. Failed logins of one user from one address are one row per 10
// minutes, and the next row carries the count.
func TestP281_LoginAudit(t *testing.T) {
	h := newLoginHarness(t)
	for range 3 {
		h.postLogin(t, loginWrongPW, "")
	}
	rec := h.postLogin(t, loginAdminPW, "")
	c := parseSetCookie(loginSetCookie(rec))
	if c == nil {
		t.Fatalf("login: %d", rec.Code)
	}
	h.req(t, http.MethodPost, "/logout", "", nil, c)
	for action, n := range map[string]int{auditLogin: 1, auditLogout: 1, auditLoginFail: 1} {
		got := p281Audit(t, h.e.env.DB, action)
		if len(got) != n {
			t.Fatalf("%s rows = %d, want %d", action, len(got), n)
		}
		if got[0].ActorName != "Admin" || got[0].ActorID == 0 || got[0].Remote != "192.0.2.1" {
			t.Errorf("%s row = %+v, want the Admin and the address", action, got[0])
		}
	}

	var f failedLogins
	u := &store.User{ID: 77, Name: "Priya", Role: roleViewer}
	log := logOf(ServerDeps{})
	for i := range 4 {
		f.record(context.Background(), h.e.env.DB, u, "10.1.1.1", srvNow.Add(time.Duration(i)*time.Minute), log)
	}
	f.record(context.Background(), h.e.env.DB, u, "10.1.1.1", srvNow.Add(failedLoginWindow), log)
	var details []string
	for _, ev := range p281Audit(t, h.e.env.DB, auditLoginFail) {
		if ev.ActorName == "Priya" {
			details = append(details, ev.Detail)
		}
	}
	if len(details) != 2 || !strings.Contains(strings.Join(details, " "), `"earlier_failures":3`) {
		t.Errorf("coalesced rows = %q, want 2 rows, one with 3 earlier failures", details)
	}
}
