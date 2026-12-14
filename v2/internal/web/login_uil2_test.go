package web

// UI-L2 (UI flow findings 2026-12-04): login records had no client address, so a run of failed logins could not
// be traced to a machine. Every login record now carries remote=<host of RemoteAddr>; a forwarded header is
// never used (anyone can send one).

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestUIL2_LoginLogHasClientAddress(t *testing.T) {
	h := newLoginHarness(t)
	for _, pw := range []string{loginWrongPW, loginAdminPW} {
		form := url.Values{"name": {"Admin"}, "password": {pw}, "next": {"/status"}}
		h.req(t, http.MethodPost, "/login", form.Encode(), map[string]string{"X-Forwarded-For": "203.0.113.9"}, nil)
	}
	var lines []string
	for _, l := range strings.Split(h.e.logs.String(), "\n") {
		if strings.Contains(l, "msg=login") {
			lines = append(lines, l)
		}
	}
	if len(lines) != 2 {
		t.Fatalf("login records = %d, want 2:\n%s", len(lines), h.e.logs.String())
	}
	// httptest.NewRequest sets RemoteAddr 192.0.2.1:1234.
	for _, l := range lines {
		if !strings.Contains(l, "remote=192.0.2.1") || strings.Contains(l, "1234") || strings.Contains(l, "203.0.113.9") {
			t.Errorf("login record %q: want remote=192.0.2.1 (host only, no forwarded address)", l)
		}
	}
	if !strings.Contains(lines[0], "outcome=fail") || !strings.Contains(lines[1], "outcome=ok") {
		t.Errorf("records = %q, want fail then ok", lines)
	}
}
