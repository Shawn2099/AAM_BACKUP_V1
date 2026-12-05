package web

import (
	"net/http"
	"strings"
	"testing"
)

func TestLoginShowsPasswordChanged(t *testing.T) {
	h := newLoginHarness(t)
	const line = "AAM Backup changed the password. Log in again."
	if body := h.req(t, http.MethodGet, "/login?done=password_changed", "", nil, nil).Body.String(); !strings.Contains(body, line) {
		t.Errorf("notice missing:\n%s", body)
	}
	if body := h.req(t, http.MethodGet, "/login", "", nil, nil).Body.String(); strings.Contains(body, line) {
		t.Error("notice shown without done=password_changed")
	}
}
