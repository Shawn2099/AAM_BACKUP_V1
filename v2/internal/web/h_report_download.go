package web

// GET /reports/{kind}/{file} (17 s6.13, viewer): one report of a completed period as HTML or CSV. The
// file is "<period ID>.<ext>"; the period ID is parsed by report.ParsePeriod (weekly: the report Monday
// YYYY-MM-DD, monthly: YYYY-MM). The PDF is M7: its address answers 404 until then.

import (
	"fmt"
	"net/http"
	"path"
	"strings"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/report"
)

// reportRenders is the number of PDF and CSV renders that may run at once (P281).
const reportRenders = 2

// reportHTMLPolicy replaces the site policy for the HTML report only. The report is also the mail body, so it
// can only be styled by style attributes, which "style-src 'self'" drops. Scripts and every outside source stay
// forbidden.
const reportHTMLPolicy = "default-src 'none'; style-src 'unsafe-inline'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'"

// reportDownloadHandler is GET /reports/{kind}/{file} (17 s6.13).
func reportDownloadHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	renders := make(chan struct{}, reportRenders)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind := report.Kind(r.PathValue("kind"))
		if kind != report.KindWeekly && kind != report.KindMonthly {
			writeReportNotFound(w)
			return
		}
		file := r.PathValue("file")
		ext := path.Ext(file)
		if ext != ".html" && ext != ".csv" && ext != ".pdf" {
			writeReportNotFound(w)
			return
		}
		p, err := report.ParsePeriod(kind, strings.TrimSuffix(file, ext))
		if err != nil {
			writeReportNotFound(w)
			return
		}
		now := clockOf(d)()
		if p.End.After(now) {
			writeReportNotFound(w)
			return
		}
		if d.Store == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		cfg := configOf(d)
		if cfg == nil {
			log.Error("report_download", "err", "no config loaded")
			writeMessage(w, programErrorMessage())
			return
		}

		// A PDF or CSV render takes memory: at most reportRenders run at once, the others wait.
		if ext != ".html" {
			select {
			case renders <- struct{}{}:
				defer func() { <-renders }()
			case <-r.Context().Done():
				return
			}
		}

		in, rows, err := report.LoadInput(r.Context(), d.Store, cfg, p, dashboardBaseURL(cfg), now, buildinfo.Version)
		if err != nil {
			log.Error("report_download", "kind", string(kind), "period", p.ID(), "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		if in.DashboardURL == "" {
			log.Info("report_dashboard_url_unset", "kind", string(kind), "period", p.ID())
		}
		m := report.Build(in)
		// Opening the HTML page of a report is reading it, not a download.
		done := func() {
			audit(r.Context(), d.Store, log, actorOf(r), auditReportDl, string(kind), map[string]any{"period": p.ID(), "format": ext[1:]})
		}

		if ext == ".html" {
			body, err := report.RenderHTML(m)
			if err != nil {
				log.Error("report_download", "kind", string(kind), "period", p.ID(), "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Disposition", "inline")
			w.Header().Set("Content-Security-Policy", reportHTMLPolicy)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
			return
		}

		if ext == ".pdf" {
			body, err := report.RenderPDF(m)
			if err != nil {
				log.Error("report_download", "kind", string(kind), "period", p.ID(), "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
			done()
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="aam-%s-%s.pdf"`, kind, p.ID()))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
			return
		}

		body, err := report.RenderCSV(m, rows)
		if err != nil {
			log.Error("report_download", "kind", string(kind), "period", p.ID(), "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		done()
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="aam-%s-%s.csv"`, kind, p.ID()))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
}

// writeReportNotFound is the 404 of an unknown report kind, extension or period, or of a period that has
// not ended (17 s6.15).
func writeReportNotFound(w http.ResponseWriter) {
	writeMessage(w, message{
		Code:     http.StatusNotFound,
		Title:    "Page Not Found",
		Lines:    []string{"There is no report at this address."},
		LinkHref: "/reports",
		LinkText: "Go To Reports",
	})
}

// dashboardBaseURL is the public dashboard base address for the report links: dashboard.public_url without
// a trailing slash, or "" when it is not set (the HTML then has no status link).
func dashboardBaseURL(cfg *config.Config) string {
	return strings.TrimRight(strings.TrimSpace(cfg.Dashboard.PublicURL), "/")
}
