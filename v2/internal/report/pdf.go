package report

// The report PDF (W11, docs/ui/REPORT_DESIGN.md): A4 portrait, drawn with gofpdf primitives and the built-in
// Helvetica. Page 1 is the overview (verdict, tiles, destinations or the month strips, open problems); page 2 is
// the details (exceptions, nights, timeline or calendar, who did what, weekly checks). A table or a section that
// does not fit continues on a new page with the same header band (the short one) and the table header again.
// Every state has an icon shape and a word, so a black and white print reads the same.

import (
	"bytes"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/phpdave11/gofpdf"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
)

// Page geometry in mm (REPORT_DESIGN.md section 4).
const (
	pgW        = 210.0
	pgML       = 12.0
	pgCW       = 186.0 // content width
	pgBandH    = 27.0  // full header band
	pgBandSmH  = 14.0  // short header band of a continuation page
	pgTop      = 33.0  // content top under the full band
	pgTopSm    = 20.0  // content top under the short band
	pgBottom   = 270.0 // content stops here; the footer rule is at 284.5
	ptMM       = 0.3528
	tableRowH  = 7.0
	tableLineH = 4.0
)

type rgb [3]int

var (
	colAccent  = rgb{27, 79, 143}
	colMuted   = rgb{74, 90, 110}
	colBody    = rgb{28, 39, 51}
	colTHFill  = rgb{238, 243, 249}
	colLine    = rgb{213, 221, 232}
	colCardBrd = rgb{207, 216, 228}
	colCardBg  = rgb{247, 249, 252}
	colHair    = rgb{227, 232, 239}
	colZebra   = rgb{250, 251, 253}
	colWhite   = rgb{255, 255, 255}
	colHeadSub = rgb{214, 228, 245}
)

// palette is fill, text and border of a level.
type palette struct{ fill, text, border rgb }

func levelPalette(l Level) palette {
	switch l {
	case LevelOK:
		return palette{rgb{228, 244, 236}, rgb{11, 107, 63}, rgb{159, 211, 183}}
	case LevelWarn:
		return palette{rgb{255, 241, 204}, rgb{122, 59, 0}, rgb{232, 197, 102}}
	case LevelError:
		return palette{rgb{253, 236, 234}, rgb{179, 38, 30}, rgb{235, 165, 159}}
	}
	return palette{rgb{241, 243, 246}, rgb{100, 113, 128}, rgb{197, 205, 216}}
}

type iconKind int

const (
	iconSafe iconKind = iota
	iconTriangle
	iconCross
	iconDash
	iconCheckShield
)

func levelIcon(l Level) iconKind {
	switch l {
	case LevelOK:
		return iconSafe
	case LevelWarn:
		return iconTriangle
	case LevelError:
		return iconCross
	}
	return iconDash
}

// pdfOut is what the renderer made: the file, the page count and every string it drew (the tests read the texts).
type pdfOut struct {
	Bytes []byte
	Pages int
	Texts []string
}

// RenderPDF renders m as an A4 portrait PDF (W11).
func RenderPDF(m Model) ([]byte, error) {
	out, err := renderPDF(m)
	return out.Bytes, err
}

type headerMode int

const (
	headOverview headerMode = iota
	headDetails
	headContinued
)

type pdfR struct {
	f     *gofpdf.Fpdf
	tr    func(string) string
	m     Model
	y     float64
	hmode headerMode
	texts []string
}

func renderPDF(m Model) (pdfOut, error) {
	m = nasFirst(m)
	f := gofpdf.New("P", "mm", "A4", "")
	r := &pdfR{f: f, m: m, tr: f.UnicodeTranslatorFromDescriptor("")}
	f.SetMargins(pgML, pgTop, pgML)
	f.SetAutoPageBreak(false, 0)
	f.SetTitle(r.t(pdfHeaderTitle(m)+", "+periodTitle(m)), true)
	f.SetCreator("AAM Backup", true)
	f.SetLineCapStyle("round")
	f.SetLineJoinStyle("round")
	f.AliasNbPages("{nb}")
	f.SetHeaderFunc(r.drawHeader)
	f.SetFooterFunc(r.drawFooter)

	r.hmode = headOverview
	f.AddPage()
	r.verdictBand()
	r.kpiTiles()
	if m.Kind == KindMonthly {
		r.monthNights()
		r.legend()
		r.trendCards()
		r.checksTable("Weekly Checks In "+m.Period.Start.In(buildinfo.IST()).Format("January"), true)
		r.openProblems()
		r.offBox()
	} else {
		r.destinations()
		r.legend()
		r.openProblems()
		r.offBox()
		r.emailSection("Email", mailSummary(m)+" Full run list: attached CSV.")
	}

	// The details start on a new page. When the overview already runs on a continuation page, they follow on it.
	if r.hmode != headContinued {
		r.hmode = headDetails
		f.AddPage()
	} else {
		r.y += 4
	}
	r.exceptions()
	if m.Kind == KindMonthly {
		r.calendar()
		r.legend()
		r.weekByWeek()
		r.people()
		r.emailSection("Email And Files", mailSummary(m)+" Every backup run of the month is in the attached CSV.")
	} else {
		r.nightByNight()
		r.legend()
		r.timeline()
		r.people()
		r.checksTable("Weekly Checks", false)
	}

	var buf bytes.Buffer
	if err := f.Output(&buf); err != nil {
		return pdfOut{}, fmt.Errorf("report pdf generate: %w", err)
	}
	return pdfOut{Bytes: buf.Bytes(), Pages: f.PageCount(), Texts: r.texts}, nil
}

// ---- text and shape primitives -------------------------------------------------------------------------------

// t makes a string safe for the built-in font and translates it to the font's code page.
func (r *pdfR) t(s string) string { return r.tr(pdfSafe(s)) }

func (r *pdfR) rec(s string) { r.texts = append(r.texts, s) }

func (r *pdfR) fill(c rgb) { r.f.SetFillColor(c[0], c[1], c[2]) }
func (r *pdfR) draw(c rgb) { r.f.SetDrawColor(c[0], c[1], c[2]) }
func (r *pdfR) ink(c rgb)  { r.f.SetTextColor(c[0], c[1], c[2]) }

func (r *pdfR) font(size float64, bold bool) {
	style := ""
	if bold {
		style = "B"
	}
	r.f.SetFont("Helvetica", style, size)
}

// width is the width of s in mm at the given size.
func (r *pdfR) width(s string, size float64, bold bool) float64 {
	r.font(size, bold)
	return r.f.GetStringWidth(r.t(s))
}

// txt draws s with its baseline at y. align is "L" (x is the left edge), "R" (x is the right edge) or "C".
func (r *pdfR) txt(x, y float64, s string, size float64, bold bool, c rgb, align string) {
	r.rec(s)
	r.txtLine(x, y, s, size, bold, c, align)
}

// txtLine is txt without the record (the lines of a wrapped text are recorded once, whole).
func (r *pdfR) txtLine(x, y float64, s string, size float64, bold bool, c rgb, align string) {
	r.font(size, bold)
	r.ink(c)
	w := r.f.GetStringWidth(r.t(s))
	switch align {
	case "R":
		x -= w
	case "C":
		x -= w / 2
	}
	r.f.Text(x, y, r.t(s))
}

// wrap breaks s into lines no wider than w mm.
func (r *pdfR) wrap(s string, w, size float64, bold bool) []string {
	r.font(size, bold)
	fits := func(x string) bool { return r.f.GetStringWidth(r.t(x)) <= w }
	var lines []string
	cur := ""
	for _, word := range strings.Fields(pdfSafe(s)) {
		cand := word
		if cur != "" {
			cand = cur + " " + word
		}
		if fits(cand) {
			cur = cand
			continue
		}
		if cur != "" {
			lines = append(lines, cur)
			cur = ""
		}
		// A word wider than the line is cut at the width.
		for !fits(word) {
			n := 1
			for n < len(word) && fits(word[:n+1]) {
				n++
			}
			lines = append(lines, word[:n])
			word = word[n:]
		}
		cur = word
	}
	if cur != "" || len(lines) == 0 {
		lines = append(lines, cur)
	}
	return lines
}

func (r *pdfR) rrect(x, y, w, h, rad float64, fill, border *rgb, lw float64) {
	style := ""
	if fill != nil {
		r.fill(*fill)
		style += "F"
	}
	if border != nil {
		r.draw(*border)
		r.f.SetLineWidth(lw)
		style += "D"
	}
	if style == "" {
		return
	}
	r.f.RoundedRect(x, y, w, h, rad, "1234", style)
}

func ptr(c rgb) *rgb { return &c }

// baselineFor is the baseline that centres text of the given size on cy.
func baselineFor(cy, size float64) float64 { return cy + 0.36*size*ptMM }

// icon draws one of the four night shapes (24-unit grid scaled to size mm) with its centre at cx, cy.
func (r *pdfR) icon(kind iconKind, cx, cy, size float64, c rgb) {
	k := size / 24
	x0, y0 := cx-size/2, cy-size/2
	p := func(x, y float64) (float64, float64) { return x0 + x*k, y0 + y*k }
	r.draw(c)
	r.fill(c)
	r.f.SetLineWidth(2.2 * k)
	line := func(ax, ay, bx, by float64) {
		x1, y1 := p(ax, ay)
		x2, y2 := p(bx, by)
		r.f.Line(x1, y1, x2, y2)
	}
	switch kind {
	case iconSafe:
		x, y := p(12, 12)
		r.f.Circle(x, y, 10*k, "D")
		line(7, 12.5, 10.5, 16)
		line(10.5, 16, 17, 8.5)
	case iconTriangle:
		var pts []gofpdf.PointType
		for _, q := range [][2]float64{{12, 3}, {22, 20}, {2, 20}} {
			x, y := p(q[0], q[1])
			pts = append(pts, gofpdf.PointType{X: x, Y: y})
		}
		r.f.Polygon(pts, "D")
		line(12, 9.5, 12, 14.5)
		x, y := p(12, 17.2)
		r.f.Circle(x, y, 1.15*k, "F")
	case iconCross:
		x, y := p(12, 12)
		r.f.Circle(x, y, 10*k, "D")
		line(8.5, 8.5, 15.5, 15.5)
		line(15.5, 8.5, 8.5, 15.5)
	case iconDash:
		line(7, 12, 17, 12)
	case iconCheckShield:
		var pts []gofpdf.PointType
		for _, q := range [][2]float64{{12, 2}, {20, 5}, {20, 12}, {17.5, 17.5}, {12, 22}, {6.5, 17.5}, {4, 12}, {4, 5}} {
			x, y := p(q[0], q[1])
			pts = append(pts, gofpdf.PointType{X: x, Y: y})
		}
		r.f.Polygon(pts, "D")
		line(8.5, 12, 11, 14.5)
		line(11, 14.5, 16, 9.5)
	}
}

// pill draws a rounded label with an icon and a bold word, left edge x, top y. It returns the width.
func (r *pdfR) pill(x, y, h float64, l Level, text string, size float64, maxW float64) float64 {
	pal := levelPalette(l)
	iconS := h * 0.72
	pad := h * 0.42
	textW := r.width(text, size, true)
	w := pad + iconS + 1.3 + textW + pad
	lines := []string{text}
	if maxW > 0 && w > maxW {
		avail := maxW - pad*2 - iconS - 1.3
		lines = r.wrap(text, avail, size, true)
		textW = 0
		for _, ln := range lines {
			textW = math.Max(textW, r.width(ln, size, true))
		}
		w = pad + iconS + 1.3 + textW + pad
	}
	lh := size * ptMM * 1.25
	hh := math.Max(h, float64(len(lines))*lh+1.6)
	r.rrect(x, y, w, hh, math.Min(hh/2, 2.2), ptr(pal.fill), nil, 0)
	r.icon(levelIcon(l), x+pad+iconS/2, y+hh/2, iconS, pal.text)
	r.rec(text)
	top := y + hh/2 - float64(len(lines))*lh/2
	for i, ln := range lines {
		r.txtLine(x+pad+iconS+1.3, top+lh*(float64(i)+0.78), ln, size, true, pal.text, "L")
	}
	return w
}

// pillHeight is the height pill draws for text within maxW.
func (r *pdfR) pillHeight(h float64, text string, size, maxW float64) float64 {
	iconS := h * 0.72
	pad := h * 0.42
	if maxW <= 0 || r.width(text, size, true)+pad*2+iconS+1.3 <= maxW {
		return h
	}
	lines := r.wrap(text, maxW-pad*2-iconS-1.3, size, true)
	return math.Max(h, float64(len(lines))*size*ptMM*1.25+1.6)
}

// ---- page chrome -----------------------------------------------------------------------------------------------

func pdfHeaderTitle(m Model) string {
	if m.Kind == KindMonthly {
		return "AAM Backup Monthly Report"
	}
	return "AAM Backup Weekly Report"
}

func (r *pdfR) drawHeader() {
	m := r.m
	if r.hmode == headContinued {
		r.fill(colAccent)
		r.f.Rect(0, 0, pgW, pgBandSmH, "F")
		r.txt(pgML, 8.6, pdfHeaderTitle(m), 10.5, true, colWhite, "L")
		r.txt(pgW-pgML, 8.6, periodTitle(m)+", continued", 9, false, colHeadSub, "R")
		r.y = pgTopSm
		return
	}
	r.fill(colAccent)
	r.f.Rect(0, 0, pgW, pgBandH, "F")
	r.icon(iconCheckShield, 17, 12, 10, colWhite)
	r.f.SetLineWidth(0.5)
	r.txt(25, 13.4, pdfHeaderTitle(m), 17, true, colWhite, "L")
	r.txt(25, 21.2, periodTitle(m), 10.5, false, colHeadSub, "L")
	// Firm name (at most two lines) and the made-at line, right aligned.
	firm := r.wrap(m.FirmName, 84, 10, true)
	if len(firm) > 2 {
		firm = firm[:2]
		firm[1] = strings.TrimSpace(firm[1]) + "..."
	}
	y := 12.4
	if len(firm) > 1 {
		y = 9.6
	}
	r.rec(m.FirmName)
	for _, ln := range firm {
		r.txtLine(pgW-pgML, y, ln, 10, true, colWhite, "R")
		y += 4.6
	}
	sub := madeAt(m)
	if r.hmode == headDetails {
		sub = "Details"
	}
	r.txt(pgW-pgML, math.Max(y+0.6, 18.6), sub, 8.5, false, colHeadSub, "R")
	r.y = pgTop
}

func (r *pdfR) drawFooter() {
	r.draw(colLine)
	r.f.SetLineWidth(0.3)
	r.f.Line(pgML, 284.5, pgML+pgCW, 284.5)
	n := r.f.PageNo()
	r.f.SetFont("Helvetica", "", 7.5)
	s := fmt.Sprintf("Page %d of {nb}", n)
	w := r.f.GetStringWidth(strings.ReplaceAll(s, "{nb}", "00"))
	r.txt(pgML, 288.4, r.footerFit(pgCW-w-4), 7.5, false, colMuted, "L")
	r.rec("Page")
	r.f.SetFont("Helvetica", "", 7.5)
	r.ink(colMuted)
	r.f.Text(pgML+pgCW-w, 288.4, s)
}

// footerFit is the footer text, with the firm name cut short ("...") when the line would run into the page
// number: a long firm name must not print over "Page 1 of 2".
func (r *pdfR) footerFit(maxW float64) string {
	r.font(7.5, false)
	text := pdfFooterText(r.m)
	firm := []rune(r.m.FirmName)
	for len(firm) > 0 && r.f.GetStringWidth(r.t(text)) > maxW {
		firm = firm[:len(firm)-1]
		m := r.m
		m.FirmName = strings.TrimSpace(string(firm)) + "..."
		text = pdfFooterText(m)
	}
	return text
}

// newPage starts a continuation page.
func (r *pdfR) newPage() {
	r.hmode = headContinued
	r.f.AddPage()
}

// ensure starts a new page when h mm do not fit under y.
func (r *pdfR) ensure(h float64) {
	if r.y+h > pgBottom {
		r.newPage()
	}
}

// heading draws a section heading and moves y to the first line of the section. need is the height that must
// fit under it, so a heading is never left alone at the bottom of a page.
func (r *pdfR) heading(title string, need float64) {
	r.ensure(8 + need)
	r.txt(pgML, r.y+4.6, title, 11.5, true, colAccent, "L")
	r.draw(colLine)
	r.f.SetLineWidth(0.3)
	r.f.Line(pgML, r.y+6.4, pgML+pgCW, r.y+6.4)
	r.y += 9
}

func (r *pdfR) gap(h float64) { r.y += h }

// ---- verdict, tiles -----------------------------------------------------------------------------------------------

type vline struct {
	text   string
	size   float64
	bold   bool
	col    rgb
	dot    bool
	indent float64
	before float64 // extra space above
}

// flowLines wraps the items to width and returns the placed lines (baselines relative to y0) and the height used.
type placed struct {
	text   string
	x, y   float64
	size   float64
	bold   bool
	col    rgb
	dot    bool
	whole  string // set on the first line of an item: the text to record
	indent float64
}

func (r *pdfR) flowLines(items []vline, x, width, y0 float64) ([]placed, float64) {
	var out []placed
	y := y0
	for _, it := range items {
		lh := it.size * ptMM * 1.38
		textX := x + it.indent
		w := width - it.indent
		if it.dot {
			textX += 3.4
			w -= 3.4
		}
		lines := r.wrap(it.text, w, it.size, it.bold)
		y += it.before
		for i, ln := range lines {
			if i == 0 {
				y += lh * 0.78
			} else {
				y += lh
			}
			p := placed{text: ln, x: textX, y: y, size: it.size, bold: it.bold, col: it.col, indent: it.indent}
			if i == 0 {
				p.whole = it.text
				p.dot = it.dot
			}
			out = append(out, p)
		}
		y += lh * 0.22
	}
	return out, y - y0
}

func (r *pdfR) drawPlaced(ps []placed, dotX float64, dotCol rgb) {
	for _, p := range ps {
		if p.whole != "" {
			r.rec(p.whole)
		}
		if p.dot {
			r.fill(dotCol)
			r.f.Circle(dotX+p.indent, p.y-p.size*ptMM*0.33, 0.7, "F")
		}
		r.txtLine(p.x, p.y, p.text, p.size, p.bold, p.col, "L")
	}
}

// leftBarBox draws a rounded box with the status colour on a 2.2 mm bar on its left edge.
func (r *pdfR) leftBarBox(x, y, w, h, rad float64, pal palette) {
	r.rrect(x, y, w, h, rad, ptr(pal.fill), ptr(pal.border), 0.3)
	r.f.ClipRoundedRect(x, y, w, h, rad, false)
	r.fill(pal.text)
	r.f.Rect(x, y, 2.2, h, "F")
	r.f.ClipEnd()
}

func (r *pdfR) verdictBand() {
	m := r.m
	l := verdictLevel(m)
	pal := levelPalette(l)
	x, w := pgML, pgCW
	textX := x + 17
	var items []vline
	items = append(items, vline{text: string(m.Badge), size: 15, bold: true, col: pal.text})
	if m.NoBackups {
		items = append(items, vline{text: reasonNoBackups, size: 10, bold: true, col: pal.text})
	} else {
		items = append(items, vline{text: verdict(m), size: 10, bold: true, col: pal.text, before: 0.8})
	}
	first := true
	for _, reason := range m.BadgeReasons {
		if m.NoBackups && reason == reasonNoBackups {
			continue
		}
		b := vline{text: reason, size: 8.8, col: pal.text, dot: true, indent: 1.5}
		if first {
			b.before = 1.6
			first = false
		}
		items = append(items, b)
	}
	if m.NoBackups {
		card := noBackup(m)
		items = append(items, vline{text: "What Happened", size: 9, bold: true, col: pal.text, before: 2.2})
		for _, s := range card.What {
			items = append(items, vline{text: s, size: 8.8, col: pal.text})
		}
		items = append(items, vline{text: "Is Your Data At Risk?", size: 9, bold: true, col: pal.text, before: 1.4})
		for _, s := range card.Risk {
			items = append(items, vline{text: s, size: 8.8, col: pal.text})
		}
		items = append(items, vline{text: "What To Do", size: 9, bold: true, col: pal.text, before: 1.4})
		items = append(items, vline{text: "Contact Support now.", size: 8.8, col: pal.text})
		items = append(items, vline{text: "Fault Code AAM-RPT-01", size: 8, col: pal.text, before: 1.4})
	}
	ps, h := r.flowLines(items, textX, w-17-5, r.y+4.2)
	h += 5.2
	h = math.Max(h, 22)
	r.leftBarBox(x, r.y, w, h, 3, pal)
	r.icon(levelIcon(l), x+10, r.y+9.4, 9, pal.text)
	r.drawPlaced(ps, textX, pal.text)
	r.y += h + 5
}

func (r *pdfR) kpiTiles() {
	tiles := kpis(r.m)
	const tw, th = 43.5, 23.0
	for i, k := range tiles {
		x := pgML + float64(i)*47.5
		r.rrect(x, r.y, tw, th, 3, ptr(colCardBg), ptr(colCardBrd), 0.3)
		r.txt(x+4.5, r.y+6.2, k.Label, 7.5, false, colMuted, "L")
		r.rec(k.Value)
		r.txtLine(x+4.5, r.y+13.6, k.Value, 15, true, colAccent, "L")
		if k.Unit != "" {
			vw := r.width(k.Value, 15, true)
			r.txt(x+4.5+vw+1.5, r.y+13.6, k.Unit, 8.5, false, colMuted, "L")
		}
		size := 7.5
		lines := r.wrap(k.Note, tw-9, size, false)
		if len(lines) > 1 {
			size = 6.8
			lines = r.wrap(k.Note, tw-9, size, false)
		}
		r.rec(k.Note)
		for j, ln := range lines {
			if j > 2 {
				break
			}
			r.txtLine(x+4.5, r.y+18.2+float64(j)*3.0, ln, size, false, colMuted, "L")
		}
	}
	r.y += th + 6
}

// ---- weekly: destination cards ---------------------------------------------------------------------------------------

func (r *pdfR) legend() {
	r.ensure(8)
	items := []struct {
		l Level
		s string
	}{{LevelOK, "Safe"}, {LevelWarn, "Some Files Skipped"}, {LevelError, "Did Not Run Or Failed"}, {LevelOff, "No Night Due"}}
	x := pgML
	for _, it := range items {
		pal := levelPalette(it.l)
		r.rrect(x, r.y, 4, 4, 1, ptr(pal.fill), ptr(pal.border), 0.2)
		r.icon(levelIcon(it.l), x+2, r.y+2, 3, pal.text)
		r.txt(x+5.5, r.y+3.1, it.s, 7.5, false, colMuted, "L")
		x += 5.5 + r.width(it.s, 7.5, false) + 7
	}
	r.y += 9
}

// cardRow is one "key / value" row of a destination card; a value can have several lines, each with a muted
// second line (the time of a weekly check).
type cardRow struct {
	key   string
	lines [][2]string // value, muted note
}

func (r *pdfR) targetRows(t TargetSummary) []cardRow {
	rows := []cardRow{{key: "Good nights", lines: [][2]string{{goodNightsText(t), ""}}}}
	if n := notGood(t); n > 0 {
		rows = append(rows, cardRow{key: "Nights not good", lines: [][2]string{{fmt.Sprintf("%d", n), ""}}})
	}
	lg := "never"
	if t.LastGoodAt != nil {
		lg = htmlTime(*t.LastGoodAt)
	}
	rows = append(rows, cardRow{key: "Last good backup", lines: [][2]string{{lg, ""}}})
	chk := cardRow{key: "Weekly check"}
	for _, c := range t.LastChecks {
		chk.lines = append(chk.lines, [2]string{c.FY + " " + c.Label, htmlTime(c.At)})
	}
	if len(t.LastChecks) == 0 {
		chk.lines = [][2]string{{"No check yet", ""}}
	}
	rows = append(rows, chk)
	files := cardRow{key: "Files protected"}
	for _, d := range t.Data {
		v := d.FY + ": " + thousands(d.Files)
		if s := sizeText(d.Bytes); s != "" {
			v += " (" + s + ")"
		}
		files.lines = append(files.lines, [2]string{v, ""})
	}
	if len(t.Data) == 0 {
		files.lines = [][2]string{{"none yet", ""}}
	}
	return append(rows, files)
}

const cardW = 91.0

// cardLayout measures the content of a destination card under its header (rows, tags, why line).
func (r *pdfR) cardTags(t TargetSummary) []string {
	var tags []string
	if t.ManualOnly {
		tags = append(tags, "Manual Only")
	}
	if t.FirstUpload {
		tags = append(tags, "First Backup Not Finished")
	}
	return tags
}

func (r *pdfR) cardHeight(t TargetSummary) float64 {
	h := 9.0 + 5.0 // header + label
	if len(r.cardTags(t)) > 0 {
		h += 7
	}
	h += 12.5 + 1 // strip
	if why := noNightsWhy(t); why != "" {
		h += float64(len(r.wrap(why, cardW-8, 7.2, false)))*3.2 + 1.5
	}
	h += 2
	for _, row := range r.targetRows(t) {
		for _, ln := range row.lines {
			h += 5.2
			if ln[1] != "" {
				h += 3.6
			}
		}
		h += 0.8
	}
	return h + 3
}

func (r *pdfR) destinations() {
	m := r.m
	r.heading("Destinations", 40)
	if len(m.Targets) == 0 {
		r.emptyRow("No destination is turned on.")
		return
	}
	var maxH float64
	for _, t := range m.Targets {
		maxH = math.Max(maxH, r.cardHeight(t))
	}
	r.ensure(maxH)
	for i, t := range m.Targets {
		x := pgML + float64(i%2)*(cardW+4)
		if i > 0 && i%2 == 0 {
			r.y += maxH + 4
			r.ensure(maxH)
		}
		r.destinationCard(x, r.y, maxH, t)
	}
	r.y += maxH + 5
}

func (r *pdfR) destinationCard(x, y, h float64, t TargetSummary) {
	m := r.m
	lvl := targetLevel(m, t)
	r.rrect(x, y, cardW, h, 3, ptr(colWhite), ptr(colCardBrd), 0.3)
	r.f.ClipRoundedRect(x, y, cardW, h, 3, false)
	r.fill(colTHFill)
	r.f.Rect(x, y, cardW, 9, "F")
	r.f.ClipEnd()
	r.txt(x+4, y+6.2, headName(t.Target), 11, true, colAccent, "L")
	chip := levelBadgeWord(lvl)
	cw := r.width(chip, 7.5, true) + 5.4*0.42*2 + 5.4*0.72 + 1.3
	r.pill(x+cardW-4-cw, y+2, 5, lvl, chip, 7.5, 0)
	cy := y + 9
	if tags := r.cardTags(t); len(tags) > 0 {
		cx := x + 4
		for _, tag := range tags {
			tw := r.width(tag, 7.2, true) + 5
			r.rrect(cx, cy+1.6, tw, 4.4, 1.5, ptr(levelPalette(LevelOff).fill), ptr(levelPalette(LevelOff).border), 0.2)
			r.txt(cx+2.5, cy+4.7, tag, 7.2, true, colMuted, "L")
			cx += tw + 2
		}
		cy += 7
	}
	label := "Nights, " + periodTitle(m)
	r.txt(x+4, cy+4.2, label, 7.5, false, colMuted, "L")
	cy += 5.6
	r.strip(x+4, cy, cardW-8, stripCells(m, t.Target), 11, 1.2, false)
	cy += 12.5 + 1
	if why := noNightsWhy(t); why != "" {
		r.rec(why)
		for _, ln := range r.wrap(why, cardW-8, 7.2, false) {
			r.txtLine(x+4, cy+2.6, ln, 7.2, false, colMuted, "L")
			cy += 3.2
		}
		cy += 1.5
	}
	cy += 2
	for _, row := range r.targetRows(t) {
		r.txt(x+4, cy+3.9, row.key, 8.5, false, colMuted, "L")
		vw := cardW - 8 - r.width(row.key, 8.5, false) - 3
		for _, ln := range row.lines {
			vlines := r.wrap(ln[0], vw, 8.5, true)
			r.rec(ln[0])
			for _, vl := range vlines {
				r.txtLine(x+cardW-4, cy+3.9, vl, 8.5, true, colBody, "R")
				cy += 5.2
			}
			cy -= 5.2
			if ln[1] != "" {
				r.txt(x+cardW-4, cy+8.0, ln[1], 7.5, false, colMuted, "R")
				cy += 3.6
			}
			cy += 5.2
		}
		cy += 0.8
	}
}

// strip draws the nights of one destination as a row of cells. monthly is the 30-cell heat strip (day number,
// icon and weekday letter in a narrow cell); otherwise the weekday letter is on top.
func (r *pdfR) strip(x, y, w float64, cells []StripCell, h, gap float64, monthly bool) {
	if len(cells) == 0 {
		return
	}
	extra := 0.0
	if monthly {
		for _, c := range cells {
			if c.MondayGap {
				extra += 1
			}
		}
	}
	cw := (w - gap*float64(len(cells)-1) - extra) / float64(len(cells))
	if !monthly {
		cw = math.Min(cw, 10.5)
	}
	cx := x
	for _, c := range cells {
		if monthly && c.MondayGap {
			cx += 1
		}
		pal := levelPalette(nightLevel(c.Night.State))
		r.rrect(cx, y, cw, h, 1.6, ptr(pal.fill), ptr(pal.border), 0.2)
		if monthly {
			r.txtNoRec(cx+cw/2, y+3.3, fmt.Sprint(c.Day), 5.6, true, pal.text, "C")
			r.icon(levelIcon(nightLevel(c.Night.State)), cx+cw/2, y+6.5, math.Min(3.6, cw-1), pal.text)
			r.txtNoRec(cx+cw/2, y+10.8, c.Letter, 5, false, pal.text, "C")
		} else {
			r.txtNoRec(cx+cw/2, y+3.8, c.Letter, 6.5, true, pal.text, "C")
			r.icon(levelIcon(nightLevel(c.Night.State)), cx+cw/2, y+7.6, 4.6, pal.text)
		}
		cx += cw + gap
	}
}

// txtNoRec draws a small mark that is not a content string (day numbers, weekday letters).
func (r *pdfR) txtNoRec(x, y float64, s string, size float64, bold bool, c rgb, align string) {
	r.txtLine(x, y, s, size, bold, c, align)
}

// ---- open problems, turned off, email --------------------------------------------------------------------------------

func (r *pdfR) emptyRow(text string) {
	pal := levelPalette(LevelOff)
	lines := r.wrap(text, pgCW-10, 8.4, false)
	h := float64(len(lines))*4 + 4
	r.ensure(h)
	r.rrect(pgML, r.y, pgCW, h, 2.5, ptr(pal.fill), nil, 0)
	r.rec(text)
	for i, ln := range lines {
		r.txtLine(pgML+5, r.y+2+3+float64(i)*4, ln, 8.4, false, colMuted, "L")
	}
	r.y += h + 3
}

func (r *pdfR) openProblems() {
	m := r.m
	r.heading("Open Problems", 14)
	l := problemLevel(m)
	if len(m.OpenFaults)+len(m.OpenDecisions) == 0 {
		pal := levelPalette(LevelOK)
		r.rrect(pgML, r.y, pgCW, 9, 2.5, ptr(pal.fill), ptr(pal.border), 0.3)
		r.icon(iconSafe, pgML+6, r.y+4.5, 4.4, pal.text)
		r.txt(pgML+11.5, r.y+5.6, "No open problems.", 8.8, true, pal.text, "L")
		r.y += 9 + 5
		return
	}
	pal := levelPalette(l)
	row := func(head, body string) {
		items := []vline{{text: head, size: 8.8, bold: true, col: pal.text}}
		if strings.TrimSpace(body) != "" {
			items = append(items, vline{text: strings.TrimSpace(body), size: 8.6, col: colBody})
		}
		ps, h := r.flowLines(items, pgML+13, pgCW-13-5, 0)
		h += 5
		r.ensure(h)
		ps, _ = r.flowLines(items, pgML+13, pgCW-13-5, r.y+2.4)
		r.leftBarBox(pgML, r.y, pgCW, h, 2.5, pal)
		r.icon(levelIcon(l), pgML+7.5, r.y+h/2, 5, pal.text)
		r.drawPlaced(ps, 0, pal.text)
		r.y += h + 2.5
	}
	for _, o := range m.OpenDecisions {
		head, body := openLines(o, true)
		row(head, body)
	}
	for _, o := range m.OpenFaults {
		head, body := openLines(o, false)
		row(head, body)
	}
	r.y += 3
}

func (r *pdfR) offBox() {
	m := r.m
	if len(m.OffTargets) == 0 {
		return
	}
	r.heading("Turned Off", 12)
	pal := levelPalette(LevelOff)
	for _, off := range m.OffTargets {
		s := offLine(off.Label, off.Since)
		lines := r.wrap(s, pgCW-10, 8.4, false)
		h := float64(len(lines))*4 + 5
		r.ensure(h)
		r.rrect(pgML, r.y, pgCW, h, 2.5, ptr(pal.fill), nil, 0)
		r.draw(pal.border)
		r.f.SetLineWidth(0.3)
		r.f.SetDashPattern([]float64{1, 1}, 0)
		r.f.RoundedRect(pgML, r.y, pgCW, h, 2.5, "1234", "D")
		r.f.SetDashPattern([]float64{}, 0)
		r.rec(s)
		for i, ln := range lines {
			r.txtLine(pgML+5, r.y+3.6+2+float64(i)*4, ln, 8.4, false, colMuted, "L")
		}
		r.y += h + 2.5
	}
	r.y += 3
}

func (r *pdfR) emailSection(title, text string) {
	r.heading(title, 8)
	lines := r.wrap(text, pgCW, 8.8, false)
	r.rec(text)
	for _, ln := range lines {
		r.ensure(5)
		r.txtLine(pgML, r.y+3.4, ln, 8.8, false, colBody, "L")
		r.y += 4.4
	}
	r.y += 4
}

// ---- tables -------------------------------------------------------------------------------------------------------------

type tcol struct {
	title string
	w     float64
}

// tcell is the content of one table cell: text, or a pill (level, icon and word).
type tcell struct {
	text  string
	bold  bool
	muted bool
	pill  bool
	level Level
}

func (r *pdfR) cellHeight(c tcell, w float64) float64 {
	if c.pill {
		return r.pillHeight(4.4, c.text, 7.5, w-3) + 2.6
	}
	return float64(len(r.wrap(c.text, w-5, 8.3, c.bold)))*tableLineH + 3.2
}

func (r *pdfR) tableHeader(cols []tcol) {
	r.rrect(pgML, r.y, pgCW, tableRowH, 0.8, ptr(colTHFill), nil, 0)
	x := pgML
	for _, c := range cols {
		r.txt(x+2.5, r.y+4.7, c.title, 8, true, colAccent, "L")
		x += c.w
	}
	r.y += tableRowH
}

// table draws rows under a header; a row that does not fit moves to a new page, and the header is drawn again.
func (r *pdfR) table(cols []tcol, rows [][]tcell) {
	if len(rows) == 0 {
		return
	}
	first := 0.0
	for i, c := range rows[0] {
		first = math.Max(first, r.cellHeight(c, cols[i].w))
	}
	r.ensure(tableRowH + math.Max(first, tableRowH))
	r.tableHeader(cols)
	for ri, row := range rows {
		h := tableRowH
		for i, c := range row {
			h = math.Max(h, r.cellHeight(c, cols[i].w))
		}
		if r.y+h > pgBottom {
			r.newPage()
			r.tableHeader(cols)
		}
		if ri%2 == 0 {
			r.fill(colZebra)
			r.f.Rect(pgML, r.y, pgCW, h, "F")
		}
		x := pgML
		for i, c := range row {
			w := cols[i].w
			if c.pill {
				ph := r.pillHeight(4.4, c.text, 7.5, w-3)
				r.pill(x+1.5, r.y+(h-ph)/2, 4.4, c.level, c.text, 7.5, w-3)
			} else {
				lines := r.wrap(c.text, w-5, 8.3, c.bold)
				col := colBody
				if c.muted {
					col = colMuted
				}
				r.rec(c.text)
				top := r.y + (h-float64(len(lines))*tableLineH)/2
				for li, ln := range lines {
					r.txtLine(x+2.5, top+2.9+float64(li)*tableLineH, ln, 8.3, c.bold, col, "L")
				}
			}
			x += w
		}
		r.draw(colHair)
		r.f.SetLineWidth(0.2)
		r.f.Line(pgML, r.y+h, pgML+pgCW, r.y+h)
		r.y += h
	}
	r.y += 5
}

// ---- detail sections --------------------------------------------------------------------------------------------------

func (r *pdfR) exceptions() {
	m := r.m
	r.heading("Backups And Weekly Checks That Need Attention", 16)
	if len(m.Exceptions) == 0 {
		r.emptyRow("AAM Backup found no problems in this period.")
		return
	}
	cols := []tcol{{"Date", 30}, {"Destination", 32}, {"Status", 60}, {"Problem", 64}}
	var rows [][]tcell
	for _, e := range m.Exceptions {
		lvl := LevelWarn
		if e.Action {
			lvl = LevelError
		}
		rows = append(rows, []tcell{
			{text: dayText(e.Date)}, {text: exceptionDest(e)}, {text: e.StatusLabel, pill: true, level: lvl}, {text: exceptionProblem(e)},
		})
	}
	r.table(cols, rows)
}

func (r *pdfR) nightByNight() {
	m := r.m
	r.heading("Night By Night", 50)
	if len(m.Targets) == 0 {
		r.emptyRow("No destination is turned on.")
		return
	}
	labelW, cellW, cellH, gap := 26.0, 19.8, 12.0, 1.5
	var head []StripCell
	head = stripCells(m, m.Targets[0].Target)
	if len(head) == 0 {
		r.emptyRow("No days in period.")
		return
	}
	for i, c := range head {
		x := pgML + labelW + float64(i)*(cellW+gap)
		r.txt(x+cellW/2, r.y+3.4, c.Date.Format("Mon 2 Jan"), 6.8, false, colMuted, "C")
	}
	r.y += 5
	for _, t := range m.Targets {
		r.txt(pgML, r.y+cellH/2+1.4, headName(t.Target), 9.5, true, colBody, "L")
		for i, c := range stripCells(m, t.Target) {
			x := pgML + labelW + float64(i)*(cellW+gap)
			lvl := nightLevel(c.Night.State)
			pal := levelPalette(lvl)
			r.rrect(x, r.y, cellW, cellH, 1.6, ptr(pal.fill), ptr(pal.border), 0.2)
			r.icon(levelIcon(lvl), x+cellW/2, r.y+4.3, 4.6, pal.text)
			r.txt(x+cellW/2, r.y+10, nightShort(c.Night), 6.3, true, pal.text, "C")
		}
		r.y += cellH + 1.5
	}
	r.y += 2
}

func (r *pdfR) timeline() {
	m := r.m
	r.heading("Timeline", 24)
	switch {
	case len(m.Timeline) == 0:
		r.emptyRow("No days in period.")
		return
	case len(m.Targets) == 0:
		r.emptyRow("No destination is turned on.")
		return
	}
	w := (pgCW - 34) / float64(len(m.Targets))
	cols := []tcol{{"Date", 34}}
	for _, t := range m.Targets {
		cols = append(cols, tcol{headName(t.Target), w})
	}
	var rows [][]tcell
	for _, d := range m.Timeline {
		day, _ := time.ParseInLocation(dateLayout, d.Date, buildinfo.IST())
		row := []tcell{{text: day.Format("Mon 2 Jan 2006")}}
		if day.IsZero() {
			row[0].text = dayText(d.Date)
		}
		for _, t := range m.Targets {
			n := stripCellOf(d, t.Target)
			if n.State == NightNone {
				row = append(row, tcell{text: noNightCell, muted: true})
				continue
			}
			row = append(row, tcell{text: n.Label, pill: true, level: nightLevel(n.State)})
		}
		rows = append(rows, row)
	}
	r.table(cols, rows)
}

func (r *pdfR) people() {
	m := r.m
	rows, more := peopleRows(m)
	if len(rows) == 0 {
		return
	}
	r.heading("Who Did What", 20)
	cols := []tcol{{"Date And Time", 40}, {"Person", 34}, {"Action", 112}}
	var trs [][]tcell
	for _, a := range rows {
		trs = append(trs, []tcell{{text: htmlTime(a.At)}, {text: a.Who}, {text: a.What}})
	}
	r.table(cols, trs)
	if more > 0 {
		r.y -= 2
		s := peopleMoreText(more)
		if m.Kind == KindWeekly {
			s = fmt.Sprintf("and %d more", more)
		}
		r.ensure(6)
		r.txt(pgML, r.y+3, s, 8.3, false, colMuted, "L")
		r.y += 7
	}
}

// checksTable is the Weekly Checks table: one row per destination and year, with the last weekly check.
func (r *pdfR) checksTable(title string, monthly bool) {
	m := r.m
	if len(m.Targets) == 0 {
		return
	}
	r.heading(title, 22)
	var cols []tcol
	if monthly {
		cols = []tcol{{"Destination", 36}, {"Year", 32}, {"Last weekly check", 56}, {"Result", 62}}
	} else {
		cols = []tcol{{"Destination", 36}, {"Year", 32}, {"Result", 62}, {"When", 56}}
	}
	var rows [][]tcell
	for _, cr := range checkRows(m) {
		d, fyName, when, res := tcell{text: headName(cr.Target)}, tcell{text: "-", muted: true}, tcell{text: "-", muted: true}, tcell{text: "No check yet", muted: true}
		if cr.Check != nil {
			fyName = tcell{text: cr.Check.FY}
			when = tcell{text: htmlTime(cr.Check.At)}
			res = tcell{text: cr.Check.Label, pill: true, level: checkLevel(cr.Check.State)}
		}
		if monthly {
			rows = append(rows, []tcell{d, fyName, when, res})
		} else {
			rows = append(rows, []tcell{d, fyName, res, when})
		}
	}
	r.table(cols, rows)
}

// ---- monthly ----------------------------------------------------------------------------------------------------------------

func (r *pdfR) monthNights() {
	m := r.m
	r.heading("Nights In "+m.Period.Start.In(buildinfo.IST()).Format("January"), 30)
	if len(m.Targets) == 0 {
		r.emptyRow("No destination is turned on.")
		return
	}
	for _, t := range m.Targets {
		r.ensure(24)
		r.txt(pgML, r.y+4.4, headName(t.Target), 11, true, colAccent, "L")
		sum := goodNightsText(t)
		if t.NightsTotal > 0 {
			sum = fmt.Sprintf("%d of %d good nights", t.NightsGood, t.NightsTotal)
			if n := notGood(t); n > 0 {
				sum += fmt.Sprintf(" | %s not good", countText(n, "night", "nights"))
			}
			skipped := 0
			for _, c := range stripCells(m, t.Target) {
				if c.Night.State == NightSkipped {
					skipped++
				}
			}
			if skipped > 0 {
				sum += fmt.Sprintf(" | %s with skipped files", countText(skipped, "night", "nights"))
			}
		}
		if t.LastGoodAt != nil {
			sum += " | Last good backup " + htmlTime(*t.LastGoodAt)
		}
		r.txt(pgML+pgCW, r.y+4.4, sum, 8.3, false, colMuted, "R")
		r.y += 6.6
		r.strip(pgML, r.y, pgCW, stripCells(m, t.Target), 12, 0.7, true)
		r.y += 12.5
		if why := noNightsWhy(t); why != "" {
			r.txt(pgML, r.y+3.2, why, 7.5, false, colMuted, "L")
			r.y += 4.5
		}
		r.y += 2.5
	}
	r.y += 1
}

func (r *pdfR) trendCards() {
	m := r.m
	if len(m.Targets) == 0 {
		return
	}
	r.heading("Data Protected Through The Month", 38)
	for i, t := range m.Targets {
		x := pgML + float64(i%2)*(cardW+4)
		if i > 0 && i%2 == 0 {
			r.y += 40
			r.ensure(36)
		}
		r.trendCard(x, r.y, t)
	}
	r.y += 36 + 5
}

func (r *pdfR) trendCard(x, y float64, t TargetSummary) {
	const h = 36.0
	r.rrect(x, y, cardW, h, 3, ptr(colCardBg), ptr(colCardBrd), 0.3)
	r.txt(x+4, y+6.2, headName(t.Target)+", files protected", 7.5, false, colMuted, "L")
	s := t.FilesSeries
	if len(s) == 0 {
		r.txt(x+4, y+13.6, "No good backup in this period.", 9, false, colMuted, "L")
	} else {
		last := s[len(s)-1]
		num := thousands(last.Files)
		r.rec(num)
		r.txtLine(x+4, y+13.8, num, 14, true, colAccent, "L")
		note := "files"
		if len(s) > 1 {
			if d, err := time.ParseInLocation(dateLayout, s[0].Date, buildinfo.IST()); err == nil {
				note = fmt.Sprintf("files, up from %s on %s", thousands(s[0].Files), d.Format("2 Jan"))
				if s[0].Files > last.Files {
					note = fmt.Sprintf("files, down from %s on %s", thousands(s[0].Files), d.Format("2 Jan"))
				}
				if s[0].Files == last.Files {
					note = "files, no change in this period"
				}
			}
		}
		r.txt(x+4+r.width(num, 14, true)+1.8, y+13.8, note, 8.3, false, colMuted, "L")
		r.fillTrendLine(x+5, y+19, cardW-10, h-24, s)
	}
	// Files per year at the last good backup, as a line under the card title.
	if len(t.Data) > 0 {
		var parts []string
		for _, d := range t.Data {
			v := d.FY + ": " + thousands(d.Files)
			if sz := sizeText(d.Bytes); sz != "" {
				v += " (" + sz + ")"
			}
			parts = append(parts, v)
		}
		r.txt(x+cardW-4, y+6.2, strings.Join(parts, ", "), 7.2, false, colMuted, "R")
	}
}

func (r *pdfR) fillTrendLine(x, y, w, h float64, s []FilesPoint) {
	if len(s) < 2 {
		return
	}
	lo, hi := s[0].Files, s[0].Files
	for _, p := range s {
		lo, hi = min(lo, p.Files), max(hi, p.Files)
	}
	px := func(i int) float64 { return x + w*float64(i)/float64(len(s)-1) }
	py := func(v int64) float64 {
		if hi == lo {
			return y + h/2
		}
		return y + h - h*float64(v-lo)/float64(hi-lo)
	}
	r.draw(colAccent)
	r.f.SetLineWidth(0.6)
	for i := 1; i < len(s); i++ {
		r.f.Line(px(i-1), py(s[i-1].Files), px(i), py(s[i].Files))
	}
	r.fill(colAccent)
	r.f.Circle(px(len(s)-1), py(s[len(s)-1].Files), 1.1, "F")
}

func (r *pdfR) calendar() {
	m := r.m
	r.heading("Calendar", 60)
	if len(m.Targets) == 0 {
		r.emptyRow("No destination is turned on.")
		return
	}
	const gapC, cellH = 0.8, 8.6
	var maxRows int
	for _, t := range m.Targets {
		cells := stripCells(m, t.Target)
		if len(cells) == 0 {
			continue
		}
		off := (int(cells[0].Date.Weekday()) + 6) % 7
		maxRows = max(maxRows, (off+len(cells)+6)/7)
	}
	need := 11 + float64(maxRows)*(cellH+gapC)
	r.ensure(need)
	for i, t := range m.Targets {
		x := pgML + float64(i%2)*(cardW+4)
		if i > 0 && i%2 == 0 {
			r.y += need + 3
			r.ensure(need)
		}
		r.txt(x, r.y+4, headName(t.Target), 11, true, colAccent, "L")
		cw := (cardW - 6*gapC) / 7
		for d, l := range []string{"M", "T", "W", "T", "F", "S", "S"} {
			r.txtNoRec(x+float64(d)*(cw+gapC)+cw/2, r.y+9, l, 7, false, colMuted, "C")
		}
		cells := stripCells(m, t.Target)
		if len(cells) == 0 {
			continue
		}
		off := (int(cells[0].Date.Weekday()) + 6) % 7
		for i, c := range cells {
			pos := off + i
			cx := x + float64(pos%7)*(cw+gapC)
			cy := r.y + 11 + float64(pos/7)*(cellH+gapC)
			lvl := nightLevel(c.Night.State)
			pal := levelPalette(lvl)
			r.rrect(cx, cy, cw, cellH, 1.4, ptr(pal.fill), ptr(pal.border), 0.2)
			r.txtNoRec(cx+cw/2, cy+3, fmt.Sprint(c.Day), 5.8, true, pal.text, "C")
			r.icon(levelIcon(lvl), cx+cw/2, cy+5.9, 3.6, pal.text)
		}
	}
	r.y += need + 4
}

func (r *pdfR) weekByWeek() {
	m := r.m
	rows := weekRows(m)
	if len(rows) == 0 || len(m.Targets) == 0 {
		return
	}
	r.heading("Week By Week", 24)
	goodW := 31.0
	cols := []tcol{{"Week", 28}}
	for _, t := range m.Targets {
		cols = append(cols, tcol{headName(t.Target) + " good nights", goodW})
	}
	checkW := 30.0
	cols = append(cols, tcol{"Weekly check", checkW})
	notesW := pgCW - 28 - goodW*float64(len(m.Targets)) - checkW
	cols = append(cols, tcol{"Notes", notesW})
	var trs [][]tcell
	for _, w := range rows {
		row := []tcell{{text: w.Label()}}
		for _, t := range m.Targets {
			if w.Total[t.Target] == 0 {
				row = append(row, tcell{text: "No night due", muted: true})
			} else {
				row = append(row, tcell{text: fmt.Sprintf("%d of %d", w.Good[t.Target], w.Total[t.Target])})
			}
		}
		if w.HasCheck {
			word := map[CheckState]string{CheckPassed: "Passed", CheckDifferences: "Differences", CheckNotFinished: "Not finished"}[w.Check]
			row = append(row, tcell{text: word, pill: true, level: checkLevel(w.Check)})
		} else {
			row = append(row, tcell{text: "No check", muted: true})
		}
		row = append(row, tcell{text: w.Notes, muted: w.Notes == "-"})
		trs = append(trs, row)
	}
	r.table(cols, trs)
}

// ---- helpers kept from the old renderer -----------------------------------------------------------------------------------

func pdfFooterText(m Model) string {
	server := "local"
	if m.DashboardURL != "" {
		if u, err := url.Parse(m.DashboardURL); err == nil && u.Hostname() != "" {
			server = u.Hostname()
		}
	}
	lastCheck := "none"
	var newest time.Time
	for _, tgt := range m.Targets {
		for _, l := range tgt.LastChecks {
			if l.At.After(newest) {
				newest = l.At
				lastCheck = faults.FormatDate(l.At)
			}
		}
	}
	ver := m.AppVersion
	if ver == "" {
		ver = buildinfo.Version
	}
	return fmt.Sprintf("%s  |  %s  |  AAM Backup %s  |  Last check %s", m.FirmName, server, ver, lastCheck)
}

// pdfSafe maps characters outside the Latin-1 range of the built-in Helvetica to plain text, so the font never fails.
func pdfSafe(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteRune(' ')
		case r >= 0x20 && r <= 0x7e:
			b.WriteRune(r)
		case r == '→':
			b.WriteString("->")
		case r == '—' || r == '–':
			b.WriteRune('-')
		case r == '‘' || r == '’':
			b.WriteRune('\'')
		case r == '“' || r == '”':
			b.WriteRune('"')
		case r == '…':
			b.WriteString("...")
		case r == '₹':
			b.WriteString("Rs.")
		case unicode.IsPrint(r) && r <= 0xff:
			b.WriteRune(r)
		default:
			b.WriteRune('?')
		}
	}
	return b.String()
}
