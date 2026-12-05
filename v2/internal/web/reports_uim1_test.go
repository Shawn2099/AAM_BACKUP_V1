package web

// UI-M1 (UI flow findings 2026-12-04): GET /reports/monthly/2026-11.html on an install of 2026-12-04 answered an
// "AT RISK, AAM-RPT-01 No backups recorded" report whose "Last good backup" was 2026-12-04. The page now renders
// it as "NOT INSTALLED YET" without the AT RISK badge or the AAM-RPT-01 line, and the last good backup is the
// newest one scheduled inside the period ("never" here).

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/status"
)

func TestUIM1_ReportBeforeInstallIsNotInstalled(t *testing.T) {
	now := time.Date(2026, time.December, 4, 23, 0, 0, 0, buildinfo.IST())
	e := hdEnv(t, pgConfig(t, "fy", "", 0), now)
	hstSQL(t, e.env, `INSERT OR REPLACE INTO settings("key", value) VALUES('installed_at', ?)`,
		buildinfo.TS(time.Date(2026, time.December, 4, 7, 40, 0, 0, buildinfo.IST())))
	hstAddRun(t, e.env, hstRun{Job: "backup", Target: "cloud", Status: string(status.Success),
		Started: time.Date(2026, time.December, 4, 22, 26, 0, 0, buildinfo.IST())})

	for _, path := range []string{"/reports/monthly/2026-11.html", "/reports/weekly/2026-11-30.html"} {
		rec := rpmGet(t, e, hdViewer, path)
		rpmWantStatus(t, rec, path, http.StatusOK)
		body := rec.Body.String()
		if !strings.Contains(body, "NOT INSTALLED YET") || !strings.Contains(body, "AAM Backup was not installed in this period") {
			t.Errorf("%s: body lacks the not-installed badge and line", path)
		}
		for _, bad := range []string{"AT RISK", "AAM-RPT-01", "2026-12-04 23:26"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s: body contains %q", path, bad)
			}
		}
	}
}
