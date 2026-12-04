package web

// UI-L1 (UI flow findings 2026-12-04): after POST /logout the old cookie still opened every page (the token is
// stateless; logout only cleared it in the browser). Logout now puts the token's id in a revoked set in the
// settings table: the old cookie is refused, also by a new server on the same database (a service restart),
// other sessions go on, and a login in the same second as the logout still works.
//
// The probe is POST /logout itself: it needs a valid session (accessViewer), so a refused cookie answers 303 to
// /login?next=/status, while a valid one is logged out with 303 to /login.

import (
	"context"
	"net/http"
	"testing"
	"time"

	"aam/internal/password"
	"aam/internal/store"
)

func TestUIL1_LogoutEndsTheCookieOnTheServer(t *testing.T) {
	h := newLoginHarness(t)
	old := h.session(roleAdmin)
	other := &http.Cookie{Name: sessionCookieName, Value: encodeSession(h.e.key, sessionClaims{
		Role: roleViewer, Issued: srvNow.Unix() - 60, FP: password.Fingerprint(h.admin, h.viewer)})}
	logout := func(h *loginHarness, c *http.Cookie) string {
		t.Helper()
		rec := h.req(t, http.MethodPost, "/logout", "", nil, c)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("POST /logout = %d, want 303", rec.Code)
		}
		return rec.Header().Get("Location")
	}

	if got := logout(h, old); got != "/login" {
		t.Fatalf("first logout: Location %q, want /login", got)
	}
	if got := logout(h, old); got != "/login?next=/status" {
		t.Errorf("old cookie after logout: Location %q, want /login?next=/status (not logged in)", got)
	}

	// The set is in the database: a new server on the same store (a service restart) refuses the old cookie too.
	raw, ok, err := h.e.env.DB.GetSetting(context.Background(), store.KeyWebRevokedSessions)
	if err != nil || !ok || raw == "" {
		t.Fatalf("revoked set not stored: %q %v %v", raw, ok, err)
	}
	if got := logout(restartedLoginHarness(t, h), old); got != "/login?next=/status" {
		t.Errorf("old cookie on a restarted server: Location %q, want /login?next=/status", got)
	}

	// A login in the same second issues the same value again; it must work.
	rec := h.postLogin(t, loginAdminPW, "/status")
	c := parseSetCookie(loginSetCookie(rec))
	if rec.Code != http.StatusSeeOther || c == nil || c.Value != old.Value {
		t.Fatalf("same-second login: %d, cookie %v (want the same value as the logged-out one)", rec.Code, c)
	}
	if got := logout(h, c); got != "/login" {
		t.Errorf("same-second login cookie refused: Location %q, want /login", got)
	}

	// Another browser's session is not ended by these logouts.
	if got := logout(h, other); got != "/login" {
		t.Errorf("other session: Location %q, want /login (still valid)", got)
	}
}

// TestUIL1_RevokedSetExpires: an entry lives until its cookie would expire, and expired entries are dropped.
func TestUIL1_RevokedSetExpires(t *testing.T) {
	set, ok := parseRevoked(`{"x":1}`)
	if !ok || len(set) != 1 {
		t.Fatalf("parseRevoked = %v %v", set, ok)
	}
	if _, ok := parseRevoked("{not json"); ok {
		t.Errorf("parseRevoked accepted bad JSON")
	}
	r := revokedSessions{sessionID("v"): srvNow.Unix() + 10}
	if !r.isRevoked("v", srvNow) || r.isRevoked("v", srvNow.Add(10*time.Second)) || r.isRevoked("w", srvNow) {
		t.Errorf("isRevoked window wrong")
	}
}

// restartedLoginHarness builds a second server (as after a service restart) on the database and key of h.
func restartedLoginHarness(t *testing.T, h *loginHarness) *loginHarness {
	t.Helper()
	d := ServerDeps{Paths: h.e.env.Paths, Store: h.e.env.DB, Secrets: h.e.env.Secrets,
		Now: func() time.Time { return srvNow }}
	srv, err := newServer(d, loginRoutes(d, newLoginGate(password.Verify, func(time.Duration) {}, logOf(d))))
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	e := *h.e
	e.srv = srv
	return &loginHarness{e: &e, admin: h.admin, viewer: h.viewer}
}
