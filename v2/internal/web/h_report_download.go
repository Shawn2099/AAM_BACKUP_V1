package web

// GET /reports/{kind}/{file} (17 s6.13, viewer): one report of a completed period as HTML or CSV. The
// file is "<period ID>.<ext>"; the period ID is parsed by report.ParsePeriod (weekly: the report Monday
// YYYY-MM-DD, monthly: YYYY-MM). The PDF is M7: its address answers 404 until then.

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/fy"
	"aam/internal/report"
	"aam/internal/store"
)

// reportDownloadHandler is GET /reports/{kind}/{file} (17 s6.13).
func reportDownloadHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind := report.Kind(r.PathValue("kind"))
		if kind != report.KindWeekly && kind != report.KindMonthly {
			writeReportNotFound(w)
			return
		}
		file := r.PathValue("file")
		ext := path.Ext(file)
		if ext != ".html" && ext != ".csv" {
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

		in, rows, err := reportInputOf(r.Context(), d.Store, cfg, p, now)
		if err != nil {
			log.Error("report_download", "kind", string(kind), "period", p.ID(), "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		if in.DashboardURL == "" {
			log.Info("report_dashboard_url_unset", "kind", string(kind), "period", p.ID())
		}
		m := report.Build(in)

		if ext == ".html" {
			body, err := report.RenderHTML(m)
			if err != nil {
				log.Error("report_download", "kind", string(kind), "period", p.ID(), "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Disposition", "inline")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
			return
		}

		body, err := report.RenderCSV(m, rows)
		if err != nil {
			log.Error("report_download", "kind", string(kind), "period", p.ID(), "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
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
		Title:    "Page not found",
		Lines:    []string{"There is no report at this address."},
		LinkHref: "/reports",
		LinkText: "Go to the reports page",
	})
}

// reportInputOf loads the report input of period p from the store (16 s6.10 step 2) for every enabled
// target, and returns the run rows of the period that the CSV lists (backup rows, then audit rows).
// Build filters the rows again, so the store reads only need to be right in the period's window.
func reportInputOf(ctx context.Context, db *store.DB, cfg *config.Config, p report.Period, now time.Time) (report.Input, []store.Run, error) {
	in := report.Input{
		Kind:         p.Kind,
		Period:       p,
		FirmName:     cfg.FirmName,
		GeneratedAt:  now,
		AppVersion:   buildinfo.Version,
		DashboardURL: dashboardBaseURL(cfg),
	}
	var rows []store.Run
	currentFY := fy.Of(now).Name()
	for _, target := range targetNames(cfg) {
		backup, err := db.RowsInPeriod(ctx, "backup", target, p.Start, p.End)
		if err != nil {
			return report.Input{}, nil, err
		}
		audits, err := db.RowsInPeriod(ctx, "weekly_audit", target, p.Start, p.End)
		if err != nil {
			return report.Input{}, nil, err
		}
		ti := report.TargetInput{Target: target, BackupRows: backup, AuditRows: audits}

		baseline, err := db.GetTime(ctx, store.KeyBaselineSince(target))
		if err != nil {
			return report.Input{}, nil, err
		}
		if baseline != nil {
			good, err := db.HasGoodSince(ctx, target, *baseline)
			if err != nil {
				return report.Input{}, nil, err
			}
			ti.FirstUpload = !good
		}

		if ti.LastAudit, err = db.NewestTerminal(ctx, "weekly_audit", target, ""); err != nil {
			return report.Input{}, nil, err
		}
		if ti.LastGood, err = db.LastGoodForTarget(ctx, target); err != nil {
			return report.Input{}, nil, err
		}
		for _, name := range fysOf(backup, currentFY) {
			g, err := db.LastGoodForFY(ctx, target, name)
			if err != nil {
				return report.Input{}, nil, err
			}
			if g != nil {
				ti.NewestGoodPerFY = append(ti.NewestGoodPerFY, *g)
			}
		}

		in.Targets = append(in.Targets, ti)
		rows = append(rows, backup...)
		rows = append(rows, audits...)
	}

	incidents, err := db.OpenIncidents(ctx, nil)
	if err != nil {
		return report.Input{}, nil, err
	}
	notes, err := db.NotificationsBetween(ctx, p.Start, p.End)
	if err != nil {
		return report.Input{}, nil, err
	}
	in.OpenIncidents = incidents
	in.Notifications = notes
	return in, rows, nil
}

// fysOf returns the distinct FY names of the rows, in first-seen order, plus the current FY (16 s3:
// LastGoodForFY for each FY seen in BackupRows plus the current FY).
func fysOf(rows []store.Run, current string) []string {
	seen := map[string]bool{current: true}
	out := []string{current}
	for _, r := range rows {
		if !seen[r.FY] {
			seen[r.FY] = true
			out = append(out, r.FY)
		}
	}
	return out
}

// dashboardBaseURL is the public dashboard base address for the report links: dashboard.public_url without
// a trailing slash, or "" when it is not set (the HTML then has no status link).
func dashboardBaseURL(cfg *config.Config) string {
	return strings.TrimRight(strings.TrimSpace(cfg.Dashboard.PublicURL), "/")
}
