package report

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"net/url"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
)

// The mail body is an html/template document with inline CSS only (16 s6.7). layout.html.tmpl holds
// the shared body; weekly.html.tmpl and monthly.html.tmpl only name the report in the title and the
// heading.
//
//go:embed templates/*.html.tmpl
var templatesFS embed.FS

// badgeStyles are the inline styles of the verdict box: green, amber, red and grey (16 s6.7).
var badgeStyles = map[Badge]template.CSS{
	BadgeProtected:       "background:#dcfce7;color:#14532d;border:1px solid #86d9a4;",
	BadgeAttentionNeeded: "background:#fef3c7;color:#663c00;border:1px solid #f0c75e;",
	BadgeAtRisk:          "background:#fde2e2;color:#8a1c1c;border:1px solid #f0a0a0;",
	BadgeNotInstalled:    "background:#eef0f4;color:#3d434d;border:1px solid #c5c9d3;",
}

// htmlFuncs are the helpers the templates call. They only format values; nothing here reads I/O.
var htmlFuncs = template.FuncMap{
	"htmlTime":    htmlTime,
	"headName":    headName,
	"dayText":     dayText,
	"htmlTimePtr": htmlTimePtr,
	"targetName":  faults.TargetPhrase,
	"badgeStyle":  badgeStyle,
	"sizeText":    sizeText,
	"statusLink":  statusLink,
	"serverName":  serverName,
	"reportTitle": reportTitle,
	"verdict":     verdict,
	"notGood":     notGood,
	"offLine":     offLine,
	"noBackup":    noBackup,
}

// kindTemplates holds one parsed template set per report kind.
var kindTemplates = map[Kind]*template.Template{
	KindWeekly:  parseKindTemplate("weekly.html.tmpl"),
	KindMonthly: parseKindTemplate("monthly.html.tmpl"),
}

// parseKindTemplate parses the shared layout and one kind file. It panics on a broken template,
// which the tests catch at start-up.
func parseKindTemplate(kindFile string) *template.Template {
	return template.Must(template.New("layout.html.tmpl").Funcs(htmlFuncs).Funcs(emailFuncs).
		ParseFS(templatesFS, "templates/layout.html.tmpl", "templates/"+kindFile))
}

// RenderHTML renders the mail body of a weekly or monthly report (16 s6.7). Every value is escaped by
// html/template. The body has no script, image, frame, form, style block, event handler or url().
// The only link is the dashboard status link, and only when DashboardURL is set.
func RenderHTML(m Model) (string, error) {
	t, ok := kindTemplates[m.Kind]
	if !ok {
		return "", fmt.Errorf("RenderHTML: unknown report kind %q", m.Kind)
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "report", nasFirst(m)); err != nil {
		return "", fmt.Errorf("RenderHTML: %w", err)
	}
	return buf.String(), nil
}

// Subject returns the mail subject (16 s6.6, 03 s7.1): "[AAM Backup REPORT] <firm> - Weekly backup report
// <label>", with "Needs Attention: " before the kind name when the badge is At Risk or Needs Attention (not for
// Safe or Not Set Up Yet, UI-M1). The monthly
// prefix follows s6.6 (EC-RPT-1 is open, see the report).
func Subject(m Model) string {
	kind := "Weekly"
	if m.Kind == KindMonthly {
		kind = "Monthly"
	}
	prefix := ""
	if m.Badge == BadgeAtRisk || m.Badge == BadgeAttentionNeeded {
		prefix = "Needs Attention: "
	}
	return fmt.Sprintf("[AAM Backup REPORT] %s - %s%s backup report %s", m.FirmName, prefix, kind, m.Period.Label())
}

// htmlTime formats a time in IST for the report.
func htmlTime(t time.Time) string {
	return t.In(buildinfo.IST()).Format("2 Jan 2006 15:04")
}

// htmlTimePtr is htmlTime for an optional time; nil reads "never".
func htmlTimePtr(t *time.Time) string {
	if t == nil {
		return "never"
	}
	return htmlTime(*t)
}

// badgeStyle is the inline style of a badge; an unknown badge gets no colour.
func badgeStyle(b Badge) template.CSS {
	return badgeStyles[b]
}

// statusLink is the dashboard status page address, or "" when no usable dashboard address is set.
func statusLink(base string) string {
	u, ok := dashboardURL(base)
	if !ok {
		return ""
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/status"
	return u.String()
}

// serverName is the host part of the dashboard address, or "" when no usable address is set.
func serverName(base string) string {
	u, ok := dashboardURL(base)
	if !ok {
		return ""
	}
	return u.Host
}

// dashboardURL parses the dashboard base address. Only http and https with a host are accepted, so
// a bad configured value is never shown as a link or as a server name.
func dashboardURL(base string) (*url.URL, bool) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, false
	}
	return u, true
}
