package web

// W9: Email Weekly/Monthly Report and Download Weekly/Monthly Report follow one rule: the report of a complete
// week or month exists.

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"aam/internal/store"
)

func TestW9_ReportButtonsOneRule(t *testing.T) {
	cfg, _ := hstConfig(t, "fy", false)
	for _, kind := range []string{"weekly", "monthly"} {
		word := map[string]string{"weekly": "Weekly", "monthly": "Monthly"}[kind]
		period := map[string]string{"weekly": "week", "monthly": "month"}[kind]
		line := "You can get this report after the first complete " + period + "."

		// State 1: installed one day ago. No period has ended since the install.
		e := hdEnv(t, cfg, srvNow)
		hstSetTime(t, e.env, store.KeyInstalledAt, srvNow.Add(-24*time.Hour))
		page := hdDo(t, e, hdViewer, http.MethodGet, "/status", nil, "").Body.String()
		if strings.Contains(page, `action="/report-email/`+kind+`"`) {
			t.Errorf("%s: the email form shows before a report exists", kind)
		}
		hstWantContains(t, page, `disabled>Email `+word+` Report`, `disabled>Download `+word+` Report`, line)
		rec := hdDo(t, e, hdViewer, http.MethodPost, "/report-email/"+kind, hdFormHdr, "")
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), line) {
			t.Errorf("%s POST before a report exists: %d", kind, rec.Code)
		}

		// State 2: installed long ago. The report exists; both buttons are live and the POST is accepted.
		e = hdEnv(t, cfg, srvNow)
		hstSetTime(t, e.env, store.KeyInstalledAt, srvNow.Add(-200*24*time.Hour))
		page = hdDo(t, e, hdViewer, http.MethodGet, "/status", nil, "").Body.String()
		hstWantContains(t, page, `action="/report-email/`+kind+`"`, `href="/reports/`+kind+`/`)
		if strings.Contains(page, line) {
			t.Errorf("%s: the not-ready line shows although the report exists", kind)
		}
		rec = hdDo(t, e, hdViewer, http.MethodPost, "/report-email/"+kind, hdFormHdr, "")
		if rec.Code != http.StatusSeeOther {
			t.Errorf("%s POST with a report: %d", kind, rec.Code)
		}
	}
}
