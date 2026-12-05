package web

// 2.1.1 RP2: the HTML report is styled by style attributes only (it is also the mail body). The site policy
// "style-src 'self'" drops them, so this one route answers its own policy, still without any script source.

import (
	"net/http"
	"strings"
	"testing"
)

func TestReportHTML_PolicyKeepsInlineStyleWithoutScript(t *testing.T) {
	e, _ := rpmEnv(t)
	path := "/reports/weekly/2026-11-23.html"
	rec := rpmGet(t, e, hdViewer, path)
	rpmWantStatus(t, rec, path, http.StatusOK)
	got := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "style-src 'unsafe-inline'", "frame-ancestors 'none'"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s: policy %q lacks %q", path, got, want)
		}
	}
	if strings.Contains(got, "script-src") {
		t.Errorf("%s: policy %q allows a script source", path, got)
	}
	// The other report formats keep the site policy.
	other := "/reports/weekly/2026-11-23.csv"
	rec = rpmGet(t, e, hdViewer, other)
	if got := rec.Header().Get("Content-Security-Policy"); got != contentSecurityPolicy {
		t.Errorf("%s: policy = %q, want the site policy", other, got)
	}
}
