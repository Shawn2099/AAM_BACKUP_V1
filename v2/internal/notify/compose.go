package notify

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"net"
	"net/url"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/status"
	"aam/internal/mail"
	"aam/internal/winsys"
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

// defaultHostname gives the full DNS host name of the computer. os.Hostname gives the NetBIOS name, which
// Windows cuts to 15 characters, so a dashboard address built from it can be wrong.
var defaultHostname = func() (string, error) { return winsys.DNSHostName(), nil }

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
		hostnameFn = defaultHostname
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
	FirmName   string
	KindLabel  string
	Title      string
	What       string
	Risk       string
	Answer     string   // the one short line that opens the callout
	StepList   []string // one numbered box per step in the HTML
	Code       string   // fault code, footer only
	Reminder   string
	Link       string
	KindText   string // the kind word, not in capitals (P280)
	WeeklyLine string // the weekly report promise; "" when the weekly report is off
	Resolved   bool
	Pal        alertPalette
	FactRows   [][]alertFact // small fact tiles, two to a row
	Details    string        // the "What Happened" text, at the bottom
	Made       string        // "AAM Backup <version> on <server>"
}

// alertExtra carries facts that only some callers know. OpenFor is how long a fixed problem was open.
type alertExtra struct{ OpenFor string }

// humanDuration reads a length of time as "20 minutes", "3 hours" or "2 days 4 hours".
func humanDuration(d time.Duration) string {
	plural := func(n int, unit string) string {
		if n == 1 {
			return fmt.Sprintf("1 %s", unit)
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	switch {
	case d < time.Minute:
		return "less than 1 minute"
	case d < time.Hour:
		return plural(int(d/time.Minute), "minute")
	case d < 24*time.Hour:
		h := int(d / time.Hour)
		out := plural(h, "hour")
		if m := int(d%time.Hour) / int(time.Minute); m > 0 && h < 6 {
			out += " " + plural(m, "minute")
		}
		return out
	}
	days := int(d / (24 * time.Hour))
	out := plural(days, "day")
	if h := int(d%(24*time.Hour)) / int(time.Hour); h > 0 && days < 4 {
		out += " " + plural(h, "hour")
	}
	return out
}

// headlineFor is the one short line that opens the callout. It says only what the kind says.
func headlineFor(kindLabel string) string {
	switch kindLabel {
	case "RESOLVED":
		return resolvedLine
	case "INFO":
		return "Information only."
	case "WARNING":
		return "Please look at this."
	case "CRITICAL":
		return "Action needed now."
	}
	return "Action needed."
}

// alertFact is one small fact tile: a label and a value.
type alertFact struct{ Label, Value string }

// alertPalette is the colour set of one mail kind: the header band and the callout.
type alertPalette struct {
	Band, BandText, BandSub string // header band
	Fill, Border, Text      string // callout and first step
}

// paletteFor gives the colours of a kind label: Needs Action amber, Critical red, Warning light amber, Info blue,
// Fixed green. The same colours as the dashboard and the report email.
func paletteFor(kindLabel string) alertPalette {
	switch kindLabel {
	case "CRITICAL":
		return alertPalette{"#b91c1c", "#ffffff", "#fcd9d9", "#fdeaea", "#f0b8b8", "#a4161a"}
	case "RESOLVED":
		return alertPalette{"#0f7a4d", "#ffffff", "#d3f0e2", "#e5f6ee", "#a3dec2", "#0d6e45"}
	case "INFO":
		return alertPalette{"#1d4ed8", "#ffffff", "#d6e2fb", "#eff6ff", "#bfdbfe", "#1d4ed8"}
	case "WARNING":
		return alertPalette{"#fbbf24", "#3b2300", "#5c3b00", "#fff8e1", "#f5dc8f", "#7a4d00"}
	}
	return alertPalette{"#b45309", "#ffffff", "#fde7c8", "#fff6dd", "#f0d48a", "#7a4d00"}
}

// humanFirstReported turns a raw RFC3339 time into "1 Dec 2026, 21:45" (IST). Other text stays as it is.
func humanFirstReported(s string) string {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.In(buildinfo.IST()).Format("2 Jan 2006, 15:04")
	}
	return s
}

// madeLine is the small footer line: the product version and, when the dashboard address is known, the server.
func madeLine(baseURL string) string {
	out := "AAM Backup " + buildinfo.Version
	if u, err := url.Parse(baseURL); err == nil && u.Hostname() != "" {
		out += " on " + u.Hostname()
	}
	return out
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

func composeAlertMail(cfg *config.Config, env URLEnv, audience, kind string, critical bool, code string, vars map[string]string, target, fy string, runID *int64, reminder, firstReported string, inReplyTo string, refs []string, extra ...alertExtra) mail.Mail {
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

	runWord := ""
	if runID != nil && *runID > 0 {
		runWord = fmt.Sprintf("Backup %d", *runID)
	}
	firstReported = humanFirstReported(firstReported)

	kindLabel := kind
	if kind == "ACTION" && critical {
		kindLabel = "CRITICAL"
	}
	resolved := kind == "RESOLVED"
	answer := headlineFor(kindLabel)
	allSteps := rendered.Steps
	stepList := allSteps
	details := rendered.What
	if len(stepList) > 2 {
		// At most two steps in the box. The others stay in Details so that no fact is lost.
		details += " " + strings.Join(stepList[2:], " ")
		stepList = stepList[:2]
	}
	if resolved {
		stepList = nil
	}
	var ex alertExtra
	if len(extra) > 0 {
		ex = extra[0]
	}
	var facts []alertFact
	if w := targetWord(target); w != "" {
		facts = append(facts, alertFact{"Destination", w})
	}
	if fy != "" {
		facts = append(facts, alertFact{"FY Folder", fy})
	}
	if lg, ok := lastGoodTile(vars["last_good"]); ok && !resolved {
		facts = append(facts, alertFact{"Last Good Backup", lg})
	}
	if firstReported != "" {
		facts = append(facts, alertFact{"Open Since", firstReported})
	}
	if resolved && ex.OpenFor != "" {
		facts = append(facts, alertFact{"Open For", ex.OpenFor})
	}
	if runWord != "" {
		if resolved {
			facts = append(facts, alertFact{"Fixed By", runWord})
		} else {
			facts = append(facts, alertFact{"Backup Number", strings.TrimPrefix(runWord, "Backup ")})
		}
	}
	var factRows [][]alertFact
	for i := 0; i < len(facts); i += 2 {
		end := i + 2
		if end > len(facts) {
			end = len(facts)
		}
		factRows = append(factRows, facts[i:end])
	}
	linkShown := ""
	if baseURL != "" {
		linkShown = link
	}
	data := alertTemplateData{
		FirmName:  cfg.FirmName,
		KindLabel: kindLabel,
		Title:     rendered.Title,
		What:      rendered.What,
		Risk:      rendered.Risk,
		Answer:    answer,
		StepList:  stepList,
		Code:      code,
		Reminder:  reminder,
		Link:      linkShown,
		KindText:  kindText(kindLabel),
		Resolved:  resolved,
		Pal:       paletteFor(kindLabel),
		FactRows:  factRows,
		Details:   details,
		Made:      madeLine(baseURL),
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

	// The text part says the same as the HTML, in the same order.
	var textParts []string
	textParts = append(textParts, fmt.Sprintf("%s \u2014 %s: %s", cfg.FirmName, kindText(kindLabel), rendered.Title))
	if reminder != "" {
		textParts = append(textParts, reminder)
	}
	callout := answer
	if !resolved {
		callout += "\nIs Your Data At Risk? " + rendered.Risk
	}
	textParts = append(textParts, callout)
	if len(stepList) > 0 {
		var numbered []string
		for i, st := range stepList {
			numbered = append(numbered, fmt.Sprintf("%d. %s", i+1, st))
		}
		textParts = append(textParts, "What To Do:\n"+strings.Join(numbered, "\n"))
	}
	if baseURL != "" {
		textParts = append(textParts, "Open The Dashboard: "+link)
	}
	if len(facts) > 0 {
		var lines []string
		for _, f := range facts {
			lines = append(lines, f.Label+": "+f.Value)
		}
		textParts = append(textParts, strings.Join(lines, "\n"))
	}
	textParts = append(textParts, "Details - What Happened: "+details)
	var foot []string
	if code != "" {
		foot = append(foot, "Fault Code "+code)
	}
	if data.WeeklyLine != "" {
		foot = append(foot, data.WeeklyLine)
	}
	foot = append(foot, data.Made)
	textParts = append(textParts, strings.Join(foot, "\n"))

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

// lastGoodTile formats the last_good var for the "Last Good Backup" tile. Only a real date (with or without a
// time) makes a tile: some faults fill last_good with a phrase (the watchdog's overdue mail says "its scheduled
// time (...)"), which is the missed due time, not a last good backup, and must not appear under that label.
func lastGoodTile(lg string) (string, bool) {
	if lg == "" {
		return "", false
	}
	if t, err := time.ParseInLocation("2 Jan 2006 15:04", lg, buildinfo.IST()); err == nil {
		return t.Format("2 Jan 2006, 15:04"), true
	}
	if t, err := time.ParseInLocation("2 Jan 2006", lg, buildinfo.IST()); err == nil {
		return t.Format("2 Jan 2006"), true
	}
	return "", false
}
