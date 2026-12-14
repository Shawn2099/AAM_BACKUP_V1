// Package faults holds the canonical AAM fault catalogue and plain-English rendering helpers.
package faults

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"aam/internal/buildinfo"
)

// Kind classifies the notification severity of a fault.
type Kind string

const (
	KindAction  Kind = "ACTION"
	KindWarning Kind = "WARNING"
	KindInfo    Kind = "INFO"
	KindNone    Kind = "NONE"
)

// Who identifies who acts on a fault.
type Who string

const (
	WhoYou     Who = "you"
	WhoIT      Who = "it"
	WhoSupport Who = "support"
	WhoNobody  Who = "nobody"
)

// Fault is one entry in the canonical fault catalogue.
type Fault struct {
	Code     string
	Title    string
	Kind     Kind
	Critical bool
	Status   string
	Retry    string
	Class    string
	Who      []Who
	What     string
	Risk     string
	Steps    []string
	Vars     []string
	Retired  bool
	// RiskCloud and StepsCloud replace Risk and Steps when the text is about the cloud (DEL-01: the cloud keeps
	// no old versions of its own).
	RiskCloud  string
	StepsCloud []string
	// TitleDest adds the destination ("NAS" / "cloud") to the title, so the subject of a mail tells the
	// destinations apart (P212).
	TitleDest bool
	// Notice marks a fault that is raised about a backup that did copy the files: it asks the person to check
	// something ("if it was on purpose, do nothing"), it does not say that the backup fails (P306). An open
	// incident of such a fault makes its dashboard row amber ("needs your attention"), never red, whatever its
	// Kind; its mail (Kind, Critical) does not change.
	Notice bool
}

// IsNotice reports whether code is a notice fault (Fault.Notice). An unknown code is not a notice.
func IsNotice(code string) bool {
	f, ok := Lookup(code)
	return ok && f.Notice
}

// Rendered is the plain-English rendered text for a fault.
type Rendered struct {
	Code    string
	Title   string
	What    string
	Risk    string
	Steps   []string
	Who     []string
	Missing []string
}

// UnknownCode is the fallback fault code when an unknown code is looked up.
const UnknownCode = CodeSYS13

var varFallbacks = map[string]string{
	"target":         "backup",
	"source":         "the source folder",
	"dest":           "the backup destination",
	"fy":             "the financial year",
	"count":          "an unknown number of",
	"allowance":      "the set number of",
	"top_folders":    "(see Backup History)",
	"free":           "not known",
	"needed":         "enough space",
	"gb":             "all files",
	"last_good":      "the last good backup",
	"deadline":       "for the final backup",
	"retired_at":     "when it stopped",
	"hours":          "the set number of",
	"path":           "a file",
	"paths":          "(see Backup History)",
	"days":           "several",
	"nas_host":       "the NAS",
	"missed":         "one or more",
	"skew":           "not right",
	"version":        "a different version",
	"when":           "an earlier date",
	"period":         "this period",
	"dashboard_url":  "the dashboard",
	"faults":         "(see the dashboard)",
	"folder":         "this folder",
	"folders":        "(see Backup History)",
	"port":           "8443",
	"smtp_host":      "the email server",
	"retention_days": "the set number of",
	"minutes":        "the set number of",
}

var byCode map[string]Fault
var sortedCatalog []Fault

func init() {
	byCode = make(map[string]Fault, len(catalog))
	sortedCatalog = make([]Fault, len(catalog))
	copy(sortedCatalog, catalog)
	sort.Slice(sortedCatalog, func(i, j int) bool {
		return sortedCatalog[i].Code < sortedCatalog[j].Code
	})
	for _, f := range sortedCatalog {
		byCode[f.Code] = f
	}
}

func cloneFault(f Fault) Fault {
	if f.Who != nil {
		w := make([]Who, len(f.Who))
		copy(w, f.Who)
		f.Who = w
	}
	if f.Steps != nil {
		s := make([]string, len(f.Steps))
		copy(s, f.Steps)
		f.Steps = s
	}
	if f.StepsCloud != nil {
		s := make([]string, len(f.StepsCloud))
		copy(s, f.StepsCloud)
		f.StepsCloud = s
	}
	if f.Vars != nil {
		v := make([]string, len(f.Vars))
		copy(v, f.Vars)
		f.Vars = v
	}
	return f
}

// IsWatchdogCode reports whether code is an alert the watchdog raises (ARCHITECTURE s14): the morning missed
// check, database and settings failures it mails directly, its own state problem and the service alerts. Their
// mail also goes to notifications.support ("to us", P94).
func IsWatchdogCode(code string) bool {
	switch code {
	case CodeSYS03, CodeSYS11, CodeSYS12, CodeSYS15, CodeSVC01, CodeSVC02, CodeSVC03, CodeSVC04:
		return true
	}
	return false
}

// Lookup returns the Fault for code, or (AAM-SYS-13, false) if unknown.
func Lookup(code string) (Fault, bool) {
	if f, ok := byCode[code]; ok {
		return cloneFault(f), true
	}
	return cloneFault(byCode[UnknownCode]), false
}

// All returns a copy of the catalogue sorted by Code.
func All() []Fault {
	out := make([]Fault, len(sortedCatalog))
	for i, f := range sortedCatalog {
		out[i] = cloneFault(f)
	}
	return out
}

// Retryable reports whether code has Retry == "yes".
func Retryable(code string) bool {
	f, ok := byCode[code]
	return ok && f.Retry == "yes"
}

// FatalTransport reports whether code is one of the 7 fatal transport/probe classes.
func FatalTransport(code string) bool {
	switch code {
	case CodeCLD03, CodeCLD04, CodeCLD05, CodeCLD06, CodeCLD07, CodeNAS03, CodeDST11:
		return true
	default:
		return false
	}
}

func cleanVar(key, val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	keepNewline := key == "top_folders"
	var b strings.Builder
	b.Grow(len(val))
	runeCount := 0
	for _, r := range val {
		if runeCount == 500 {
			b.WriteString("...")
			break
		}
		if r == '\n' && keepNewline {
			b.WriteRune('\n')
		} else if unicode.IsControl(r) {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
		runeCount++
	}
	return b.String()
}

func substitute(tmpl string, norm map[string]string, missingSet map[string]bool) string {
	var b strings.Builder
	for {
		start := strings.IndexByte(tmpl, '{')
		if start < 0 {
			b.WriteString(tmpl)
			break
		}
		b.WriteString(tmpl[:start])
		end := strings.IndexByte(tmpl[start+1:], '}')
		if end < 0 {
			b.WriteString(tmpl[start:])
			break
		}
		name := tmpl[start+1 : start+1+end]
		if v, ok := norm[name]; ok && v != "" {
			b.WriteString(v)
		} else if fb, known := varFallbacks[name]; known {
			if cur := b.String(); cur == "" || strings.HasSuffix(cur, ". ") {
				fb = capFirstRune(fb)
			}
			b.WriteString(fb)
			missingSet[name] = true
		} else {
			missingSet[name] = true
		}
		tmpl = tmpl[start+1+end+1:]
	}
	return b.String()
}

func capFirstRune(s string) string {
	for i, r := range s {
		return string(unicode.ToUpper(r)) + s[i+len(string(r)):]
	}
	return s
}

// rawTarget is "cloud" or "nas" for a target variable (the key or the phrase TargetPhrase made), else "".
func rawTarget(v string) string {
	switch strings.TrimSpace(v) {
	case "nas", TargetPhrase("nas"):
		return "nas"
	case "cloud", TargetPhrase("cloud"):
		return "cloud"
	}
	return ""
}

func whoDisplay(w Who) string {
	switch w {
	case WhoYou:
		return "You"
	case WhoIT:
		return "Your IT person"
	case WhoSupport:
		return "Support (AAM Backup)"
	case WhoNobody:
		return "Nobody: it fixes itself"
	default:
		return string(w)
	}
}

// Surface is where a rendered text is read. The email says "this email"; the dashboard has no email to point at.
type Surface int

const (
	SurfaceEmail Surface = iota // email, subjects, report text (the default of Render)
	SurfaceWeb                  // the dashboard, Backup History and the confirm pages
)

// webPhrases turns the email form of a help phrase into the form for a page that is not an email. The order
// matters: the longer phrases come first.
var webPhrases = []struct{ email, web string }{
	{"If you get this email again, send it to support.", "If this problem comes back, contact support."},
	{"Send this email to support", "Contact support"},
	{"send this email to support", "contact support"},
	{"for this email", "for this problem"},
	// The reader is on the dashboard already (W-08): the button is on the card, so the step does not say where.
	{`" on the dashboard only if`, `" only if`},
	{`" on the dashboard.`, `".`},
	{"approve it on the dashboard.", "approve it."},
}

func forSurface(s string, surface Surface) string {
	if surface != SurfaceWeb {
		return s
	}
	for _, p := range webPhrases {
		s = strings.ReplaceAll(s, p.email, p.web)
	}
	return s
}

// Render renders code with vars into plain-English text for an email.
func Render(code string, vars map[string]string) Rendered {
	return RenderFor(code, vars, SurfaceEmail)
}

// RenderFor renders code with vars for the surface that shows the text.
func RenderFor(code string, vars map[string]string, surface Surface) Rendered {
	f, _ := Lookup(code)
	norm := make(map[string]string, len(varFallbacks))
	for k := range varFallbacks {
		v := cleanVar(k, vars[k])
		if k == "target" {
			v = targetsPhrase(v)
		}
		if v != "" {
			norm[k] = v
		}
	}

	// The NAS keeps removed files for nas.versions_retention_days. In the cloud, Google keeps up to 2 older
	// versions of each file for 92 days (bucket versioning, set up at installation: P205, P206). The deletion
	// text names the right keeper for each target.
	if code == CodeDEL01 && rawTarget(vars["target"]) != "nas" {
		f.Risk, f.Steps = f.RiskCloud, f.StepsCloud
	}
	// The retire button exists only on the card of the previous financial year (P4); a current-year folder has
	// no such button, so the step must not name it.
	if code == CodeSRC03 && vars["retire_button"] != "yes" && len(f.Steps) == 2 {
		f.Steps[1] = srcNoButtonStep
	}
	// The weekly report can be turned off: then the text does not promise it.
	if vars["weekly_report"] == "off" {
		for i := range f.Steps {
			f.Steps[i] = strings.ReplaceAll(f.Steps[i], weeklyReportLine, "")
		}
	}
	if norm["smtp_host"] == "" {
		f.What = strings.ReplaceAll(f.What, " ({smtp_host})", "")
	}
	if norm["dest"] == "" {
		f.What = strings.ReplaceAll(f.What, " ({dest})", "")
	}
	if norm["folder"] == "" {
		f.What = strings.ReplaceAll(f.What, ", with the name {folder},", ",")
	}

	// Without a distinct NAS address, "the NAS (the NAS)" or "the NAS (nas)" says nothing: leave the bracket out.
	if norm["nas_host"] == "" || strings.EqualFold(norm["nas_host"], "nas") {
		f.What = strings.ReplaceAll(f.What, " ({nas_host})", "")
	}

	missingSet := make(map[string]bool)
	if code == CodeLCK01 && surface == SurfaceWeb {
		// The dashboard card and Backup History list the paths on their own line (W-03): say it once.
		f.What = "During the {target} of {fy}, AAM Backup could not read the files in the list below on 3 or more nights in a row. " +
			"The backup does not have their latest versions."
	}
	what := forSurface(substitute(f.What, norm, missingSet), surface)
	risk := forSurface(substitute(f.Risk, norm, missingSet), surface)
	steps := make([]string, len(f.Steps))
	for i, s := range f.Steps {
		steps[i] = forSurface(substitute(s, norm, missingSet), surface)
	}

	who := make([]string, len(f.Who))
	for i, w := range f.Who {
		who[i] = whoDisplay(w)
	}

	var missing []string
	for k := range missingSet {
		missing = append(missing, k)
	}
	sort.Strings(missing)

	title := f.Title
	if f.TitleDest {
		title += titleDestination(vars["target"])
	}
	return Rendered{
		Code:    f.Code,
		Title:   title,
		What:    what,
		Risk:    risk,
		Steps:   steps,
		Who:     who,
		Missing: missing,
	}
}

// targetsPhrase turns the "target" variable into text. It is "cloud", "nas" or a comma-separated list of them
// ("cloud,nas"): a list reads "A and B". Anything else is empty (the fallback text is used).
func targetsPhrase(v string) string {
	var phrases []string
	for _, name := range strings.Split(v, ",") {
		name = strings.TrimSpace(name)
		// Callers may pass the phrase TargetPhrase made already; it renders as itself.
		switch name {
		case TargetPhrase("cloud"):
			name = "cloud"
		case TargetPhrase("nas"):
			name = "nas"
		}
		if name != "cloud" && name != "nas" {
			return ""
		}
		phrases = append(phrases, TargetPhrase(name))
	}
	return strings.Join(phrases, " and ")
}

// titleDestination is the " (NAS)" / " (cloud)" / " (NAS and cloud)" suffix of a title; empty when the target
// is not a known destination.
func titleDestination(target string) string {
	var names []string
	for _, name := range strings.Split(target, ",") {
		switch strings.TrimSpace(name) {
		case "cloud", TargetPhrase("cloud"):
			names = append(names, "cloud")
		case "nas", TargetPhrase("nas"):
			names = append(names, "NAS")
		default:
			return ""
		}
	}
	return " (" + strings.Join(names, " and ") + ")"
}

// TargetPhrase returns the plain-English phrase for a target name.
func TargetPhrase(target string) string {
	switch target {
	case "cloud":
		return "cloud backup"
	case "nas":
		return "NAS backup"
	default:
		return "backup"
	}
}

// FormatBytes formats a byte count with one decimal place (or integer B). One size unit set for every text:
// B, KB, MB, GB, TB. A unit is 1024 of the one before, as Windows shows file sizes.
func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB", "PB", "EB"}
	val := float64(n) / unit
	idx := 0
	for val >= unit && idx < len(units)-1 {
		val /= unit
		idx++
	}
	return fmt.Sprintf("%.1f %s", val, units[idx])
}

// FormatCount formats an integer with comma thousands separators.
func FormatCount(n int64) string {
	neg := n < 0
	s := strconv.FormatInt(n, 10)
	if neg {
		s = s[1:]
	}
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// FormatDate formats t in IST as "2 Jan 2006".
func FormatDate(t time.Time) string {
	return t.In(buildinfo.IST()).Format("2 Jan 2006")
}

// FormatDateTime formats t in IST as "2 Jan 2006 15:04".
func FormatDateTime(t time.Time) string {
	return t.In(buildinfo.IST()).Format("2 Jan 2006 15:04")
}
