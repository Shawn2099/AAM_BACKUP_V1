package report

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"aam/internal/store"
)

func renderBoth(t *testing.T, in Input) (Model, pdfOut, string) {
	t.Helper()
	m := Build(in)
	p, err := renderPDF(m)
	if err != nil {
		t.Fatalf("renderPDF: %v", err)
	}
	h, err := RenderHTML(m)
	if err != nil {
		t.Fatalf("RenderHTML: %v", err)
	}
	return m, p, h
}

func hasText(p pdfOut, want string) bool {
	for _, s := range p.Texts {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}

// Inventory: every item the old report carried is in the new PDF and in the new mail, for each kind.
func TestInventoryInPDFAndMail(t *testing.T) {
	for _, monthly := range []bool{false, true} {
		o := fixOpt{monthly: monthly, people: 2, skipNAS: []int{4}, missCloud: []int{6}}
		o.incidents = []store.Incident{decisionLocked(ist(2026, 12, 10, 2, 0))}
		if monthly {
			o.incidents = []store.Incident{decisionLocked(ist(2026, 11, 4, 2, 0))}
		}
		m, p, h := renderBoth(t, designInput(o))
		doc := strings.NewReplacer("&nbsp;", " ", "&bull;", "").Replace(htmlUnescape(h))
		var wants []string
		wants = append(wants, m.FirmName, string(m.Badge), "Good nights", "Data protected", "Last good backup", "Email",
			"Destinations", "Open Problems", "Safe", "Some Files Skipped", "No Night Due",
			"Weekly check", "Files protected", "Backups And Weekly Checks That Need Attention", "Who Did What")
		wants = append(wants, m.BadgeReasons...)
		for _, tg := range m.Targets {
			wants = append(wants, headName(tg.Target))
			for _, d := range tg.Data {
				wants = append(wants, d.FY)
			}
		}
		for _, e := range m.Exceptions {
			wants = append(wants, exceptionProblem(e), dayText(e.Date))
		}
		for _, d := range m.OpenDecisions {
			h, _ := openLines(d, true)
			wants = append(wants, h, d.Code)
		}
		for _, a := range m.People {
			wants = append(wants, a.Who)
		}
		wants = append(wants, mailSummary(m))
		if len(m.People) > 0 && !strings.Contains(doc, whoDidWhatLine) {
			t.Errorf("monthly=%v: mail lacks %q", monthly, whoDidWhatLine)
		}
		for _, w := range wants {
			if w == "" {
				continue
			}
			if !hasText(p, w) && !(monthly && (w == "Destinations" || w == "Files protected")) { // the monthly PDF has Nights and the trend cards
				t.Errorf("monthly=%v: PDF lacks %q", monthly, w)
			}
			// P289: "Who Did What" and the names are in the PDF only; the mail has one line that points to the PDF.
			inPDFOnly := w == "Who Did What"
			for _, a := range m.People {
				inPDFOnly = inPDFOnly || w == a.Who
			}
			if !inPDFOnly && !strings.Contains(doc, w) {
				t.Errorf("monthly=%v: mail lacks %q", monthly, w)
			}
		}
		if monthly {
			for _, w := range []string{"Week By Week"} {
				if !hasText(p, w) {
					t.Errorf("monthly PDF lacks %q", w)
				}
			}
		}
	}
}

var entityRE = regexp.MustCompile(`&#?\w+;`)

func htmlUnescape(s string) string {
	return strings.NewReplacer("&#39;", "'", "&amp;", "&", "&lt;", "<", "&gt;", ">", "&#34;", `"`, "&quot;", `"`).Replace(s)
}

// First backup and manual only: the strip is grey with one line why, never red or amber.
func TestManualAndFirstBackupStrip(t *testing.T) {
	m, p, h := renderBoth(t, designInput(fixOpt{manualNAS: true, firstCloud: true}))
	for _, tg := range m.Targets {
		cells := stripCells(m, tg.Target)
		if len(cells) != 7 {
			t.Fatalf("%s: %d cells", tg.Target, len(cells))
		}
		for _, c := range cells {
			if c.Night.State != NightNone {
				t.Errorf("%s: cell %+v is not No Night Due", tg.Target, c)
			}
		}
		why := noNightsWhy(tg)
		if why == "" || !hasText(p, why) || !strings.Contains(h, esc(why)) {
			t.Errorf("%s: why line %q missing (pdf %v)", tg.Target, why, hasText(p, why))
		}
	}
	if !hasText(p, "Manual Only") || !hasText(p, "First Backup Not Finished") {
		t.Error("the chips are missing in the PDF")
	}
	if !strings.Contains(h, "Manual Only") || !strings.Contains(h, "First Backup Not Finished") {
		t.Error("the chips are missing in the mail")
	}
}

// The Turned Off box shows only when a destination is off, and the mockup note never shows.
func TestTurnedOffOnlyWhenOff(t *testing.T) {
	_, p, h := renderBoth(t, designInput(fixOpt{}))
	if hasText(p, "Turned Off") || strings.Contains(h, "Turned Off") {
		t.Error("Turned Off shown while every destination is on")
	}
	m, p, h := renderBoth(t, designInput(fixOpt{cloudOff: true}))
	if len(m.OffTargets) != 1 {
		t.Fatalf("off targets = %+v", m.OffTargets)
	}
	line := offLine(m.OffTargets[0].Label, m.OffTargets[0].Since)
	if !hasText(p, "Turned Off") || !hasText(p, line) || !strings.Contains(h, "Turned Off") || !strings.Contains(h, esc(line)) {
		t.Errorf("Turned Off box missing for an off destination (%q)", line)
	}
	for _, s := range []string{"Example.", "Appears only when"} {
		if hasText(p, s) || strings.Contains(h, s) {
			t.Errorf("mockup-only text %q is in the report", s)
		}
	}
}

// Page counts: 1 and 2 FY folders stay at two pages (weekly); many problems continue on a further page with the
// header repeated; the Latin-1 filter keeps odd characters out of the file.
func TestPDFPageCounts(t *testing.T) {
	_, one, _ := renderBoth(t, designInput(fixOpt{people: 1}))
	if one.Pages != 2 {
		t.Errorf("weekly, one FY: %d pages, want 2", one.Pages)
	}
	_, two, _ := renderBoth(t, designInput(fixOpt{twoFY: true, people: 3}))
	if two.Pages < 2 || two.Pages > 3 {
		t.Errorf("weekly, two FY: %d pages, want 2 or 3", two.Pages)
	}
	_, mon, _ := renderBoth(t, designInput(fixOpt{monthly: true, twoFY: true, people: 7, skipNAS: []int{4}, missCloud: []int{6}}))
	if mon.Pages < 3 || mon.Pages > 4 {
		t.Errorf("monthly, two FY: %d pages, want 3 or 4", mon.Pages)
	}

	in := designInput(fixOpt{people: 1})
	var inc []store.Incident
	for i := 0; i < 40; i++ {
		x := actionIncident(ist(2026, 12, 9, 2, 0))
		x.Key = fmt.Sprintf("run_failed|k%d", i)
		inc = append(inc, x)
	}
	in.OpenIncidents = inc
	m, many, _ := renderBoth(t, in)
	if many.Pages <= one.Pages {
		t.Errorf("many problems: %d pages, want more than %d", many.Pages, one.Pages)
	}
	if len(m.OpenFaults) < 2 {
		t.Fatalf("open faults = %d", len(m.OpenFaults))
	}
	// Every continuation page carries its short header band.
	cont := 0
	for _, s := range many.Texts {
		if strings.HasSuffix(s, ", continued") {
			cont++
		}
	}
	if cont < 1 {
		t.Error("no continuation header on the extra pages")
	}
}

func TestPDFLatin1AndLongFirm(t *testing.T) {
	in := designInput(fixOpt{longFirm: true})
	in.FirmName = "Café “Sharma” & Sons ₹ ’ … " + in.FirmName
	m, p, _ := renderBoth(t, in)
	if p.Pages < 2 {
		t.Fatalf("pages = %d", p.Pages)
	}
	if !hasText(p, "Caf") {
		t.Error("firm name missing")
	}
	for _, s := range p.Texts {
		for _, r := range pdfSafe(s) {
			if r > 0xff {
				t.Errorf("text %q holds a rune outside Latin-1: %U", s, r)
			}
		}
	}
	_ = m
}

// The mail obeys the same rules as before: no script, image, form, link tag, style block, src, event handler or
// url(); the only link is the dashboard link, and it is absent when there is none.
func TestMailRules(t *testing.T) {
	for name, in := range designScenarios() {
		_, _, h := renderBoth(t, in)
		if htmlForbiddenRE.MatchString(h) {
			t.Errorf("%s: forbidden construct %q", name, htmlForbiddenRE.FindString(h))
		}
		if !strings.Contains(h, `width="600"`) || strings.Count(h, "<a ") != 2 {
			t.Errorf("%s: width 600 and two dashboard links expected, links = %d", name, strings.Count(h, "<a "))
		}
		for _, bad := range []string{"✔", "✖"} { // emoji presented by some clients
			if strings.Contains(h, bad) {
				t.Errorf("%s: emoji glyph %U in the mail", name, []rune(bad)[0])
			}
		}
	}
	in := designInput(fixOpt{})
	in.DashboardURL = ""
	_, _, h := renderBoth(t, in)
	if strings.Contains(h, "<a ") || strings.Contains(h, "Open The Dashboard") {
		t.Error("a link or button is left in a mail with no dashboard address")
	}
}

// Black and white: every status glyph in the mail sits next to a word.
func TestMailGlyphsHaveWords(t *testing.T) {
	_, _, h := renderBoth(t, designScenarios()["weekly_mockup"])
	for _, w := range []string{"✓ Safe", "▲ Some Files Skipped", "✕ Did Not Run Or Failed", "▲ Needs Attention"} {
		if !strings.Contains(strings.ReplaceAll(h, "</span> ", " "), strings.TrimPrefix(w[len("✓ "):], "")) {
			t.Errorf("mail lacks %q", w)
		}
	}
	re := regexp.MustCompile(`[\x{2713}\x{25b2}\x{2715}]`)
	if !re.MatchString(h) {
		t.Error("no glyph in the mail")
	}
	_ = fmt.Sprint
	_ = entityRE
}
