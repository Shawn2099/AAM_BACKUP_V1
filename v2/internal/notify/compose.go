package notify

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"net"
	"os"
	"strings"
	"time"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/mail"
)

//go:embed templates/*.tmpl
var templatesFS embed.FS

var (
	actionTmpl   = parseAlertTemplate("action.tmpl")
	warningTmpl  = parseAlertTemplate("warning.tmpl")
	infoTmpl     = parseAlertTemplate("info.tmpl")
	resolvedTmpl = parseAlertTemplate("resolved.tmpl")
)

// parseAlertTemplate parses one kind file with the shared layout.tmpl. All styles are inline (mail HTML).
func parseAlertTemplate(kindFile string) *template.Template {
	return template.Must(template.New(kindFile).
		Funcs(template.FuncMap{"inc": func(i int) int { return i + 1 }}).
		ParseFS(templatesFS, "templates/layout.tmpl", "templates/"+kindFile))
}

// URLEnv abstracts host/network lookups for DashboardURL.
type URLEnv struct {
	Hostname   func() (string, error)
	LookupHost func(host string) ([]string, error)
	LocalIPv4  func() ([]string, error)
}

// Recipients selects and deduplicates case-insensitively the recipient list for audience ("alerts" or "reports").
func Recipients(cfg *config.Config, audience string) []string {
	if cfg == nil {
		return nil
	}
	var primary, fallback []string
	if audience == "reports" {
		primary = cfg.Notifications.Reports
		fallback = cfg.Notifications.Alerts
	} else {
		primary = cfg.Notifications.Alerts
		fallback = cfg.Notifications.Reports
	}
	src := primary
	if len(src) == 0 {
		src = fallback
	}
	seen := make(map[string]struct{}, len(src))
	out := make([]string, 0, len(src))
	for _, r := range src {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		low := strings.ToLower(r)
		if _, ok := seen[low]; ok {
			continue
		}
		seen[low] = struct{}{}
		out = append(out, r)
	}
	return out
}

// RecipientsFor is Recipients plus, for a watchdog alert on the alerts audience, notifications.support (P94:
// watchdog mail also goes "to us"), deduplicated case-insensitively.
func RecipientsFor(cfg *config.Config, audience, code string) []string {
	out := Recipients(cfg, audience)
	if cfg == nil || audience != "alerts" || !faults.IsWatchdogCode(code) {
		return out
	}
	return AppendUnique(out, cfg.Notifications.Support)
}

// AppendUnique appends the trimmed, non-empty addresses of extra that are not yet in list (case-insensitive).
func AppendUnique(list, extra []string) []string {
	seen := make(map[string]struct{}, len(list)+len(extra))
	for _, r := range list {
		seen[strings.ToLower(strings.TrimSpace(r))] = struct{}{}
	}
	for _, r := range extra {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		low := strings.ToLower(r)
		if _, ok := seen[low]; ok {
			continue
		}
		seen[low] = struct{}{}
		list = append(list, r)
	}
	return list
}

// Subject formats an alert/info/resolved subject per 03 s7.1.
func Subject(firmName, kind string, critical bool, title string) string {
	tag := kind
	if kind == "ACTION" && critical {
		tag = "CRITICAL"
	}
	return fmt.Sprintf("[AAM Backup %s] %s - %s", tag, firmName, title)
}

// DashboardURL resolves the base dashboard URL without trailing slash.
func DashboardURL(cfg *config.Config, env URLEnv) string {
	if cfg == nil {
		return ""
	}
	if pub := strings.TrimSpace(cfg.Dashboard.PublicURL); pub != "" {
		return strings.TrimRight(pub, "/")
	}
	port := "8443"
	if _, p, err := net.SplitHostPort(cfg.Dashboard.Listen); err == nil && p != "" {
		port = p
	}
	hostnameFn := env.Hostname
	if hostnameFn == nil {
		hostnameFn = os.Hostname
	}
	lookupFn := env.LookupHost
	if lookupFn == nil {
		lookupFn = func(h string) ([]string, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			return net.DefaultResolver.LookupHost(ctx, h)
		}
	}
	localIPFn := env.LocalIPv4
	if localIPFn == nil {
		localIPFn = defaultLocalIPv4
	}

	host, _ := hostnameFn()
	if host != "" {
		if addrs, err := lookupFn(host); err == nil && len(addrs) > 0 {
			return fmt.Sprintf("https://%s:%s", host, port)
		}
	}
	if ips, err := localIPFn(); err == nil && len(ips) > 0 {
		return fmt.Sprintf("https://%s:%s", ips[0], port)
	}
	if host == "" {
		host = "localhost"
	}
	return fmt.Sprintf("https://%s:%s", host, port)
}

func defaultLocalIPv4() ([]string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok {
				if v4 := ipnet.IP.To4(); v4 != nil && !v4.IsLoopback() {
					out = append(out, v4.String())
				}
			}
		}
	}
	return out, nil
}

type alertTemplateData struct {
	FirmName      string
	KindLabel     string
	Title         string
	What          string
	Risk          string
	StepList      []string // one numbered row per step in the HTML
	Code          string   // fault code, HTML footer only
	Reminder      string
	RunRef        string
	Link          string
	FirstReported string
	KindText      string // the chip word, not in capitals (P280)
	WeeklyLine    string // the weekly report promise; "" when the weekly report is off
	Resolved      bool
}

// weeklyReportMailLine is the footer promise of every alert mail. It is left out when the weekly report is off.
const weeklyReportMailLine = "You get the weekly report each Monday morning. If it does not come, contact support."

// resolvedLine opens the body of a RESOLVED mail, so that it is not taken for a new problem.
const resolvedLine = "This problem is fixed. You do not need to do anything."

// targetWord is the destination as a person reads it in a list: "NAS" or "Cloud". Other values give "".
func targetWord(target string) string {
	switch target {
	case "nas":
		return "NAS"
	case "cloud":
		return "Cloud"
	}
	return ""
}

// kindText is the chip word of a mail kind: the subject tag stays in capitals (P277), the chip does not (P280).
func kindText(kindLabel string) string {
	switch kindLabel {
	case "CRITICAL":
		return "Critical"
	case "RESOLVED":
		return "Fixed"
	case "INFO":
		return "Info"
	case "WARNING":
		return "Warning"
	}
	return "Needs Action"
}

func composeAlertMail(cfg *config.Config, env URLEnv, audience, kind string, critical bool, code string, vars map[string]string, target, fy string, runID *int64, reminder, firstReported string, inReplyTo string, refs []string) mail.Mail {
	rendered := faults.Render(code, vars)
	subjTitle := rendered.Title
	if kind == "RESOLVED" {
		subjTitle = "Fixed: " + rendered.Title
	}
	subj := Subject(cfg.FirmName, kind, critical, subjTitle)
	baseURL := DashboardURL(cfg, env)
	link := baseURL + "/status"
	if runID != nil && *runID > 0 {
		link = fmt.Sprintf("%s/runs/%d", baseURL, *runID)
	}

	runRef := ""
	if runID != nil && *runID > 0 {
		parts := []string{fmt.Sprintf("Backup %d", *runID)}
		if t := targetWord(target); t != "" {
			parts = append(parts, t)
		}
		if fy != "" {
			parts = append(parts, fy)
		}
		runRef = strings.Join(parts, ", ")
	}

	steps := strings.Join(rendered.Steps, "\n")
	kindLabel := kind
	if kind == "ACTION" && critical {
		kindLabel = "CRITICAL"
	}
	data := alertTemplateData{
		FirmName:      cfg.FirmName,
		KindLabel:     kindLabel,
		Title:         rendered.Title,
		What:          rendered.What,
		Risk:          rendered.Risk,
		StepList:      rendered.Steps,
		Code:          code,
		Reminder:      reminder,
		RunRef:        runRef,
		Link:          link,
		FirstReported: firstReported,
		KindText:      kindText(kindLabel),
		Resolved:      kind == "RESOLVED",
	}
	if cfg.Jobs.WeeklyReport {
		data.WeeklyLine = weeklyReportMailLine
	}

	var htmlBuf bytes.Buffer
	switch kind {
	case "RESOLVED":
		_ = resolvedTmpl.Execute(&htmlBuf, data)
	case "WARNING":
		_ = warningTmpl.Execute(&htmlBuf, data)
	case "INFO":
		_ = infoTmpl.Execute(&htmlBuf, data)
	default:
		_ = actionTmpl.Execute(&htmlBuf, data)
	}

	var textParts []string
	textParts = append(textParts, fmt.Sprintf("%s — %s: %s", cfg.FirmName, kindText(kindLabel), rendered.Title))
	if kind == "RESOLVED" {
		textParts = append(textParts, resolvedLine)
	}
	textParts = append(textParts, "What Happened: "+rendered.What)
	textParts = append(textParts, "Is Your Data At Risk? "+rendered.Risk)
	textParts = append(textParts, "What To Do:\n"+steps)
	if reminder != "" {
		textParts = append(textParts, reminder)
	}
	if firstReported != "" {
		textParts = append(textParts, "First reported: "+firstReported)
	}
	if runRef != "" {
		textParts = append(textParts, "Backup: "+runRef)
	}
	textParts = append(textParts, "Dashboard: "+link)
	if data.WeeklyLine != "" {
		textParts = append(textParts, data.WeeklyLine)
	}

	return mail.Mail{
		To:         RecipientsFor(cfg, audience, code),
		Subject:    subj,
		HTML:       htmlBuf.String(),
		Text:       strings.Join(textParts, "\n\n"),
		InReplyTo:  inReplyTo,
		References: refs,
	}
}

func eventLogForRun(runID int64, job, target, fy, st, code string) (id int, level string, msg string) {
	s := status.Status(st)
	switch s {
	case status.Success, status.Verified, status.PendingBackup:
		id, level = 200, "INFO"
	case status.SkippedFiles, status.Partial, status.AuditIncomplete:
		id, level = 201, "WARN"
	case status.Failed, status.CheckFailed, status.Missed, status.Abandoned, status.AuditFailed:
		id, level = 202, "ERROR"
	case status.Blocked:
		id, level = 203, "ERROR"
	default:
		return 0, "", ""
	}
	parts := []string{status.Label(s, "", 0), "-", job}
	if target != "" {
		parts = append(parts, target)
	}
	if fy != "" {
		parts = append(parts, fy)
	}
	parts = append(parts, fmt.Sprintf("run %d", runID))
	if code != "" {
		parts = append(parts, code)
	}
	return id, level, strings.Join(parts, " ")
}
