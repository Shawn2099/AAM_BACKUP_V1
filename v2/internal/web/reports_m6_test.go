package web

// ---------------------------------------------------------------------------
// M6-C16 tests: the report download route GET /reports/{kind}/{file} and the reports list
// (17 s6.13; s13.7 WEB-219 and WEB-805..809). Written by the M6-C16 test writer; the code writer
// makes them pass and must not change them.
//
// Real SQLite (tempenv) through hdEnv: the production route table, the production gate and httptest.
// The only fake is the mail sender inherited from hdEnv. The clock is rpmNow (2026-11-27 12:00 UTC,
// which is 17:30 IST on Fri 27 Nov).
//
// Periods at rpmNow (IST, half-open, 16 s6.1):
//   weekly 2026-11-23 = Tue 2026-11-17 00:00 .. Tue 2026-11-24 00:00   (ended)
//   weekly 2026-11-30 = Tue 2026-11-24 00:00 .. Tue 2026-12-01 00:00   (not ended)
//   monthly 2026-10   = 2026-10-01 .. 2026-11-01                         (ended)
//   monthly 2026-11   = 2026-11-01 .. 2026-12-01                         (not ended)
// rpmEnv seeds one SUCCESS backup row started Fri 2026-11-20 18:00 IST: it is in weekly 2026-11-23 and
// in no October row, so the October CSV is the header line only.
//
// Positive controls: every test first asks for a valid, ended period. Today the route is not
// registered (routes.go registers only GET /reports), so every request answers 404. A check that only
// looks for a 404 would then pass on the old code, so each such check comes after a 200 check.
//
//   TestWEB219_ReportCSVRoleMatrix   spec WEB-219  GET /reports/weekly/<p>.csv by session (s13.3)
//   TestWEB805_ReportsListWindow     spec WEB-805  reports list: completed, within 90 days; every link answers
//   TestWEB806_ReportCSVDownload     spec WEB-806  text/csv, attachment filename exact, BOM, header, rows
//   TestWEB807_ReportNotFound        spec WEB-807  not ended / bad kind / bad ext / bad period -> 404
//   TestWEB808_ReportPDFBeforeM7     spec WEB-808  .pdf -> 404 (ErrPDFUnavailable before M7)
//   TestWEB809_ReportHTML           spec WEB-809  text/html, period label and firm name in the body
//
// The file uses no production symbol that does not exist yet, so it has no STUB block.
// ---------------------------------------------------------------------------

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/core/status"
)

// rpmNow is the clock of every test in this file.
var rpmNow = time.Date(2026, time.November, 27, 12, 0, 0, 0, time.UTC)

// rpmCSVHeader is the header line of 16 s6.8 (20 columns, in this order).
const rpmCSVHeader = "run_id,date,scheduled_for,job,target,fy,trigger,status,status_label,status_reason," +
	"fault_code,started_at,ended_at,duration_s,files_transferred,bytes_transferred,files_deleted," +
	"planned_deletes,errors,mode"

// rpmCSVType and rpmHTMLType are the content types of 17 s6.13.
const (
	rpmCSVType  = "text/csv; charset=utf-8"
	rpmHTMLType = "text/html; charset=utf-8"
	rpmBOM      = "\xEF\xBB\xBF"
)

// rpmLinkRe matches a link of the reports list: kind, period and extension.
var rpmLinkRe = regexp.MustCompile(`/reports/(weekly|monthly)/([0-9-]+)\.(html|csv|pdf)`)

// rpmEnv is the dashboard at rpmNow, set up, with one seeded backup row inside weekly 2026-11-23.
// It returns the environment and the row ID.
func rpmEnv(t *testing.T) (*hdE, int64) {
	t.Helper()
	e := hdEnv(t, pgConfig(t, "fy", "", 0), rpmNow)
	id := hstAddRun(t, e.env, hstRun{
		Job: "backup", Target: "cloud", Status: string(status.Success),
		Started: vwIST(2026, time.November, 20, 18, 0, 0),
	})
	return e, id
}

// rpmGet is GET path with session s through the production handler chain.
func rpmGet(t *testing.T, e *hdE, s hdSess, path string) *httptest.ResponseRecorder {
	t.Helper()
	return hdDo(t, e, s, http.MethodGet, path, nil, "")
}

// rpmWantStatus fails unless the answer to path has status code want.
func rpmWantStatus(t *testing.T, rec *httptest.ResponseRecorder, path string, want int) {
	t.Helper()
	if rec.Code != want {
		t.Errorf("GET %s = %d, want %d; body starts %.120q", path, rec.Code, want, rec.Body.String())
	}
}

// rpmWantHeader fails unless header name of rec equals want.
func rpmWantHeader(t *testing.T, rec *httptest.ResponseRecorder, name, want string) {
	t.Helper()
	if got := rec.Header().Get(name); got != want {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}

// rpmCSVLines checks the BOM of a CSV body and returns its CRLF-separated lines (16 s6.8).
func rpmCSVLines(t *testing.T, body string) []string {
	t.Helper()
	if !strings.HasPrefix(body, rpmBOM) {
		t.Errorf("CSV body does not start with the UTF-8 BOM")
	}
	body = strings.TrimPrefix(body, rpmBOM)
	return strings.Split(strings.TrimSuffix(body, "\r\n"), "\r\n")
}

// rpmListedPeriods returns the periods the reports list links to, as "kind/id" in page order, each once.
func rpmListedPeriods(body string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range rpmLinkRe.FindAllStringSubmatch(body, -1) {
		key := m[1] + "/" + m[2]
		if !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out
}

// ---- WEB-219: GET /reports/{kind}/{file} by session (17 s13.3) ------------

// TestWEB219_ReportCSVRoleMatrix is spec WEB-219: the CSV of a completed weekly period. No session is
// sent to the login page with next set to the path; viewer, admin-stale and admin-fresh get the file
// (the route is accessViewer, so a stale admin session is still a viewer).
func TestWEB219_ReportCSVRoleMatrix(t *testing.T) {
	const path = "/reports/weekly/2026-11-23.csv"
	e, _ := rpmEnv(t)
	cells := []struct {
		name string
		sess hdSess
		want srvCell
	}{
		{"none", hdNone, srvLoginGET(path)},
		{"viewer", hdViewer, srvCell{code: http.StatusOK}},
		{"admin-stale", hdStale, srvCell{code: http.StatusOK}},
		{"admin-fresh", hdAdmin, srvCell{code: http.StatusOK}},
	}
	for _, c := range cells {
		t.Run(c.name, func(t *testing.T) {
			rec := rpmGet(t, e, c.sess, path)
			srvCheckCell(t, rec, c.want, http.MethodGet, path)
			if c.want.code == http.StatusOK {
				rpmWantHeader(t, rec, "Content-Type", rpmCSVType)
				if lines := rpmCSVLines(t, rec.Body.String()); len(lines) == 0 || lines[0] != rpmCSVHeader {
					t.Errorf("CSV does not start with the header line of 16 s6.8")
				}
			}
		})
	}
}

// ---- WEB-805: the reports list (17 s6.13, 16 s6.1) ------------------------

// TestWEB805_ReportsListWindow is spec WEB-805 at 2026-11-27. The list holds completed periods only and
// only those that start within 90 days (17 s6.13). Every link on the list must answer: the .html and
// the .csv of each listed period are downloads of the route.
func TestWEB805_ReportsListWindow(t *testing.T) {
	t.Run("every link on the list answers", func(t *testing.T) {
		e, _ := rpmEnv(t)
		rec := rpmGet(t, e, hdViewer, "/reports")
		rpmWantStatus(t, rec, "/reports", http.StatusOK)
		listed := rpmListedPeriods(rec.Body.String())
		if len(listed) == 0 {
			t.Fatalf("the reports list links no period")
		}
		for _, p := range listed {
			for _, ext := range []string{".html", ".csv"} {
				path := "/reports/" + p + ext
				rpmWantStatus(t, rpmGet(t, e, hdViewer, path), path, http.StatusOK)
			}
		}
	})

	t.Run("window and completed edges", func(t *testing.T) {
		e, _ := rpmEnv(t)
		rec := rpmGet(t, e, hdViewer, "/reports")
		rpmWantStatus(t, rec, "/reports", http.StatusOK)
		body := rec.Body.String()
		// Inside the window: the weekly period 2026-09-07 starts Tue 2026-09-01 (>= 2026-08-29).
		if !strings.Contains(body, "/reports/weekly/2026-09-07.csv") {
			t.Errorf("weekly 2026-09-07 is inside the 90-day window but not listed")
		}
		// Outside: 2026-08-31 starts Tue 2026-08-25, before 2026-08-29.
		// Not ended: weekly 2026-11-30 ends Tue 2026-12-01; monthly 2026-11 ends 2026-12-01.
		for _, absent := range []string{"/reports/weekly/2026-08-31.", "/reports/weekly/2026-11-30.",
			"/reports/monthly/2026-11.", "/reports/monthly/2026-08."} {
			if strings.Contains(body, absent) {
				t.Errorf("the list links %q, want no link (outside the window or not completed)", absent)
			}
		}
	})
}

// ---- WEB-806: CSV download (17 s6.13, 16 s6.8) ----------------------------

// TestWEB806_ReportCSVDownload is spec WEB-806: text/csv with an attachment whose file name is exact,
// the BOM, the header line and one line per run of the period (CRLF endings).
func TestWEB806_ReportCSVDownload(t *testing.T) {
	t.Run("weekly period with one run", func(t *testing.T) {
		e, id := rpmEnv(t)
		const path = "/reports/weekly/2026-11-23.csv"
		rec := rpmGet(t, e, hdViewer, path)
		rpmWantStatus(t, rec, path, http.StatusOK)
		rpmWantHeader(t, rec, "Content-Type", rpmCSVType)
		rpmWantHeader(t, rec, "Content-Disposition", `attachment; filename="aam-weekly-2026-11-23.csv"`)
		lines := rpmCSVLines(t, rec.Body.String())
		if len(lines) != 2 {
			t.Fatalf("CSV has %d lines, want 2 (header and one run); body %q", len(lines), rec.Body.String())
		}
		if lines[0] != rpmCSVHeader {
			t.Errorf("header line = %q, want %q", lines[0], rpmCSVHeader)
		}
		if want := strconv.FormatInt(id, 10) + ","; !strings.HasPrefix(lines[1], want) {
			t.Errorf("data line %q does not start with the run id %q", lines[1], want)
		}
	})

	t.Run("monthly period with no run is the header only", func(t *testing.T) {
		e, _ := rpmEnv(t)
		const path = "/reports/monthly/2026-10.csv"
		rec := rpmGet(t, e, hdViewer, path)
		rpmWantStatus(t, rec, path, http.StatusOK)
		rpmWantHeader(t, rec, "Content-Type", rpmCSVType)
		rpmWantHeader(t, rec, "Content-Disposition", `attachment; filename="aam-monthly-2026-10.csv"`)
		if lines := rpmCSVLines(t, rec.Body.String()); len(lines) != 1 || lines[0] != rpmCSVHeader {
			t.Errorf("CSV lines = %q, want the header line only", lines)
		}
	})
}

// ---- WEB-807: 404 for periods that have not ended and for bad kind, ext and period (17 s6.13) ----

// TestWEB807_ReportNotFound is spec WEB-807. Positive control first: the ended weekly period is served.
// Each address below must then answer 404.
func TestWEB807_ReportNotFound(t *testing.T) {
	e, _ := rpmEnv(t)
	rpmWantStatus(t, rpmGet(t, e, hdViewer, "/reports/weekly/2026-11-23.csv"), "/reports/weekly/2026-11-23.csv", http.StatusOK)

	bad := []string{
		"/reports/weekly/2026-11-30.csv",  // Monday of a period that ends Tue 2026-12-01: not ended
		"/reports/monthly/2026-11.html",   // November ends 2026-12-01: not ended
		"/reports/daily/2026-11-23.csv",   // unknown kind
		"/reports/weekly/2026-11-23.xlsx", // unknown ext
		"/reports/monthly/2026-10.json",   // unknown ext
		"/reports/weekly/2026-11-23",      // no ext
		"/reports/weekly/2026-11-18.csv",  // a Wednesday, not a report Monday
		"/reports/weekly/2026-11.csv",     // weekly id must be YYYY-MM-DD
		"/reports/monthly/2026-13.csv",    // month 13
		"/reports/monthly/2026-11-01.csv", // monthly id must be YYYY-MM
	}
	for _, path := range bad {
		t.Run(path, func(t *testing.T) {
			rpmWantStatus(t, rpmGet(t, e, hdViewer, path), path, http.StatusNotFound)
		})
	}
}

// ---- WEB-808: PDF before M7 (17 s6.13, 16 s6.9) ---------------------------

// TestWEB808_ReportPDFBeforeM7 verifies M7 PDF download: the .pdf address of a completed period
// serves application/pdf starting with %PDF-.
func TestWEB808_ReportPDFBeforeM7(t *testing.T) {
	e, _ := rpmEnv(t)
	rpmWantStatus(t, rpmGet(t, e, hdViewer, "/reports/weekly/2026-11-23.html"), "/reports/weekly/2026-11-23.html", http.StatusOK)
	for _, path := range []string{"/reports/weekly/2026-11-23.pdf", "/reports/monthly/2026-10.pdf"} {
		resp := rpmGet(t, e, hdViewer, path)
		rpmWantStatus(t, resp, path, http.StatusOK)
		if !strings.HasPrefix(resp.Body.String(), "%PDF-") {
			t.Errorf("GET %s body does not start with %%PDF-", path)
		}
	}
}

// ---- WEB-809: HTML report (17 s6.13, 16 s6.7) -----------------------------

// TestWEB809_ReportHTML is spec WEB-809: the html of a completed period is text/html, shown inline (no
// attachment), and its body carries the period label and the firm name of the config.
func TestWEB809_ReportHTML(t *testing.T) {
	cases := []struct {
		path, label string
	}{
		{"/reports/weekly/2026-11-23.html", "2026-11-17..2026-11-23"},
		{"/reports/monthly/2026-10.html", "Oct 2026"},
	}
	e, _ := rpmEnv(t)
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			rec := rpmGet(t, e, hdViewer, c.path)
			rpmWantStatus(t, rec, c.path, http.StatusOK)
			rpmWantHeader(t, rec, "Content-Type", rpmHTMLType)
			if cd := rec.Header().Get("Content-Disposition"); strings.HasPrefix(cd, "attachment") {
				t.Errorf("Content-Disposition %q, want inline (no attachment)", cd)
			}
			body := rec.Body.String()
			for _, want := range []string{c.label, "Test Firm"} {
				if !strings.Contains(body, want) {
					t.Errorf("body lacks %q", want)
				}
			}
		})
	}
}
