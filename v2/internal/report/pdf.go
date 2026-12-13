package report

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/johnfercher/maroto/v2"
	"github.com/johnfercher/maroto/v2/pkg/components/col"
	"github.com/johnfercher/maroto/v2/pkg/components/page"
	"github.com/johnfercher/maroto/v2/pkg/components/row"
	"github.com/johnfercher/maroto/v2/pkg/components/text"
	"github.com/johnfercher/maroto/v2/pkg/config"
	"github.com/johnfercher/maroto/v2/pkg/consts/align"
	"github.com/johnfercher/maroto/v2/pkg/consts/border"
	"github.com/johnfercher/maroto/v2/pkg/consts/fontstyle"
	"github.com/johnfercher/maroto/v2/pkg/consts/pagesize"
	"github.com/johnfercher/maroto/v2/pkg/core"
	"github.com/johnfercher/maroto/v2/pkg/props"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
)

// RenderPDF renders m as an A4 portrait PDF using maroto/v2's built-in default font (16 s6.9).
// Page 1 shows the verdict, one section per destination (NAS first), open problems and the mail line.
// Page 2 (and any overflow pages) shows the exceptions and the daily timeline.
func RenderPDF(m Model) ([]byte, error) {
	cfg := config.NewBuilder().
		WithPageSize(pagesize.A4).
		WithLeftMargin(14).
		WithRightMargin(14).
		WithTopMargin(14).
		WithBottomMargin(16).
		Build()

	doc := maroto.New(cfg)

	footerText := pdfFooterText(m)
	if err := doc.RegisterFooter(
		row.New(8).Add(
			text.NewCol(12, pdfSafe(footerText), props.Text{
				Size:  8,
				Color: &props.Color{Red: 100, Green: 100, Blue: 100},
				Align: align.Center,
			}),
		),
	); err != nil {
		return nil, fmt.Errorf("report pdf footer: %w", err)
	}

	// Page 1: verdict, one section per destination, problems.
	m = nasFirst(m)
	p1 := page.New()
	p1.Add(
		pdfLine(pdfHeaderTitle(m), props.Text{Size: 11, Color: pdfGrey()}),
		pdfLine(reportTitle(m), props.Text{Size: 18, Style: fontstyle.Bold}),
		pdfLine(fmt.Sprintf("%s  |  Period: %s (%s)", m.FirmName, m.Period.Label(), pdfKindLabel(m.Kind)),
			props.Text{Size: 10, Color: pdfGrey()}),
		pdfGap(),
		pdfBoxed(verdict(m), props.Text{Size: 14, Style: fontstyle.Bold, Color: pdfBadgeColor(m.Badge)}),
		pdfLine("Status: "+string(m.Badge), props.Text{Size: 10, Style: fontstyle.Bold}),
	)
	for _, reason := range m.BadgeReasons {
		p1.Add(pdfLine("- "+reason, props.Text{Size: 9, Left: 3}))
	}
	if m.NoBackups {
		card := noBackup(m)
		bold := props.Text{Size: 10, Style: fontstyle.Bold}
		p1.Add(pdfGap(), pdfBoxed("No backups recorded in this period", props.Text{Size: 12, Style: fontstyle.Bold}),
			pdfLine("What Happened", bold))
		for _, line := range card.What {
			p1.Add(pdfLine(line, props.Text{Size: 9}))
		}
		p1.Add(pdfLine("Is Your Data At Risk?", bold))
		for _, line := range card.Risk {
			p1.Add(pdfLine(line, props.Text{Size: 9}))
		}
		p1.Add(pdfLine("Step 1", bold), pdfLine("Contact support now.", props.Text{Size: 9}),
			pdfLine("Fault Code AAM-RPT-01", props.Text{Size: 9, Color: pdfGrey()}))
	}

	p1.Add(pdfGap(), pdfHeading("Backup Summary"))
	for _, tgt := range m.Targets {
		label := headName(tgt.Target)
		if tgt.ManualOnly {
			label += " (manual only)"
		}
		if tgt.FirstUpload {
			label += " (first backup not finished)"
		}
		lastGood := "never"
		if tgt.LastGoodAt != nil {
			lastGood = htmlTime(*tgt.LastGoodAt)
		}
		p1.Add(
			pdfBoxed(label, props.Text{Size: 11, Style: fontstyle.Bold}),
			pdfPair("Last good backup", lastGood),
			pdfPair("Good nights", fmt.Sprintf("%d of %d", tgt.NightsGood, tgt.NightsTotal)),
			pdfPair("Nights not good", fmt.Sprintf("%d", notGood(tgt))),
		)
		if len(tgt.LastChecks) == 0 {
			p1.Add(pdfPair("Last check", "No check yet"))
		}
		for i, c := range tgt.LastChecks {
			name := ""
			if i == 0 {
				name = "Last check"
			}
			p1.Add(pdfPair(name, fmt.Sprintf("%s: %s (%s)", c.FY, c.Label, htmlTime(c.At))))
		}
		if len(tgt.Data) == 0 {
			p1.Add(pdfPair("Files", "none yet"))
		}
		for i, d := range tgt.Data {
			name := ""
			if i == 0 {
				name = "Files"
			}
			value := fmt.Sprintf("%s: about %d files at the last good backup", d.FY, d.Files)
			if size := sizeText(d.Bytes); size != "" {
				value += " (" + size + ")"
			}
			p1.Add(pdfPair(name, value))
		}
		p1.Add(pdfGap())
	}

	if len(m.OffTargets) > 0 {
		p1.Add(pdfHeading("Turned Off"))
		for _, off := range m.OffTargets {
			p1.Add(pdfLine(offLine(off.Label, off.Since), props.Text{Size: 9}))
		}
		p1.Add(pdfGap())
	}

	p1.Add(pdfHeading("Open Problems"))
	if len(m.OpenFaults) == 0 && len(m.OpenDecisions) == 0 {
		p1.Add(pdfLine("No open problems.", props.Text{Size: 9}))
	}
	for _, of := range m.OpenFaults {
		p1.Add(pdfLine(pdfProblem(of), props.Text{Size: 9}))
	}
	if len(m.OpenDecisions) > 0 {
		p1.Add(pdfLine("You must decide on these in the dashboard", props.Text{Size: 10, Style: fontstyle.Bold}))
		for _, od := range m.OpenDecisions {
			p1.Add(pdfLine(pdfProblem(od), props.Text{Size: 9}))
		}
	}

	p1.Add(pdfGap(), pdfHeading("Email Delivery"), pdfLine(m.Mail.Text, props.Text{Size: 9}))

	// Page 2: exceptions and timeline.
	p2 := page.New()
	p2.Add(pdfHeading("Backups And Weekly Checks That Need Attention"))
	if len(m.Exceptions) == 0 {
		p2.Add(pdfLine("AAM Backup found no problems in this period.", props.Text{Size: 9}))
	}
	for _, ex := range m.Exceptions {
		p2.Add(pdfLine(fmt.Sprintf("%s  %s %s  [%s] %s: %s", dayText(ex.Date), faults.TargetPhrase(ex.Target), ex.FY,
			ex.StatusLabel, ex.Code, ex.Title), props.Text{Size: 8}))
	}

	if len(m.People) > 0 {
		p2.Add(pdfGap(), pdfHeading("Who Did What"))
		for _, a := range m.People {
			p2.Add(pdfLine(fmt.Sprintf("%s  %s: %s", htmlTime(a.At), a.Who, a.What), props.Text{Size: 8}))
		}
		if m.PeopleMore > 0 {
			p2.Add(pdfLine(fmt.Sprintf("and %d more", m.PeopleMore), props.Text{Size: 8}))
		}
	}

	p2.Add(pdfGap(), pdfHeading("Timeline"))
	switch {
	case len(m.Timeline) == 0:
		p2.Add(pdfLine("No days in period.", props.Text{Size: 9}))
	case len(m.Targets) > 0:
		width := 9 / len(m.Targets)
		timelineRow := func(first string, cells []string, p props.Text) core.Row {
			cols := []core.Col{text.NewCol(3, pdfSafe(first), p)}
			for _, c := range cells {
				cols = append(cols, text.NewCol(width, pdfSafe(c), p))
			}
			return row.New().Add(cols...)
		}
		head := make([]string, len(m.Targets))
		for i, tgt := range m.Targets {
			head[i] = headName(tgt.Target)
		}
		p2.Add(timelineRow("Date", head, props.Text{Size: 9, Style: fontstyle.Bold, Top: 1, Bottom: 1}))
		for _, day := range m.Timeline {
			cells := make([]string, len(m.Targets))
			for i, tgt := range m.Targets {
				cells[i] = day.Cells[tgt.Target]
				if cells[i] == "" {
					cells[i] = noNightCell
				}
			}
			p2.Add(timelineRow(dayText(day.Date), cells, props.Text{Size: 8, Top: 0.7, Bottom: 0.7}))
		}
	default:
		p2.Add(pdfLine("No destination is turned on.", props.Text{Size: 9}))
	}

	doc.AddPages(p1, p2)
	res, err := doc.Generate()
	if err != nil {
		return nil, fmt.Errorf("report pdf generate: %w", err)
	}
	return res.GetBytes(), nil
}

func pdfHeaderTitle(m Model) string {
	if m.Kind == KindMonthly {
		return "AAM Backup Monthly Report"
	}
	return "AAM Backup Weekly Report"
}

func pdfKindLabel(k Kind) string {
	if k == KindMonthly {
		return "monthly"
	}
	return "weekly"
}

func pdfBadgeColor(b Badge) *props.Color {
	switch b {
	case BadgeProtected:
		return &props.Color{Red: 22, Green: 120, Blue: 50}
	case BadgeAttentionNeeded:
		return &props.Color{Red: 180, Green: 110, Blue: 0}
	case BadgeNotInstalled:
		return &props.Color{Red: 90, Green: 90, Blue: 90}
	default:
		return &props.Color{Red: 190, Green: 30, Blue: 30}
	}
}

func pdfGrey() *props.Color { return &props.Color{Red: 80, Green: 80, Blue: 80} }

// pdfLine is a full-width line of text. The row takes the height of the text, so long lines wrap.
func pdfLine(s string, p props.Text) core.Row {
	p.Top, p.Bottom = 0.7, 0.7
	return row.New().Add(text.NewCol(12, pdfSafe(s), p))
}

// pdfBoxed is a line in a framed, lightly shaded box, readable in black and white.
func pdfBoxed(s string, p props.Text) core.Row {
	p.Top, p.Bottom, p.Left = 2, 2, 3
	return row.New().Add(text.NewCol(12, pdfSafe(s), p)).WithStyle(&props.Cell{
		BackgroundColor: &props.Color{Red: 242, Green: 244, Blue: 248},
		BorderColor:     &props.Color{Red: 150, Green: 155, Blue: 165},
		BorderType:      border.Full,
	})
}

func pdfHeading(s string) core.Row {
	return row.New().Add(text.NewCol(12, pdfSafe(s), props.Text{Size: 12, Style: fontstyle.Bold, Bottom: 2}))
}

// pdfPair is one "name: value" line of a destination section.
func pdfPair(name, value string) core.Row {
	return row.New().Add(
		text.NewCol(4, pdfSafe(name), props.Text{Size: 9, Left: 3, Top: 0.7, Bottom: 0.7, Color: pdfGrey()}),
		text.NewCol(8, pdfSafe(value), props.Text{Size: 9, Style: fontstyle.Bold, Top: 0.7, Bottom: 0.7}),
	)
}

func pdfGap() core.Row { return row.New(4).Add(col.New(12)) }

// pdfProblem is one open problem or open decision.
func pdfProblem(o OpenItem) string {
	line := "- " + o.Title
	if o.Code != "" {
		line += " (" + o.Code + ")"
	}
	if o.Target != "" {
		line += ", " + faults.TargetPhrase(o.Target)
	}
	if o.FY != "" {
		line += ", " + o.FY
	}
	return line + ", open since " + htmlTime(o.Since)
}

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
	return fmt.Sprintf("%s  |  %s  |  %s  |  last check %s", m.FirmName, server, ver, lastCheck)
}

// pdfSafe maps characters outside printable ASCII / CP1252-safe range so built-in Helvetica never fails.
func pdfSafe(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteRune(' ')
		case r >= 0x20 && r <= 0x7e:
			b.WriteRune(r)
		case r == '\u2192':
			b.WriteString("->")
		case r == '\u2014' || r == '\u2013':
			b.WriteRune('-')
		case unicode.IsPrint(r) && r <= 0xff:
			b.WriteRune(r)
		default:
			b.WriteRune('?')
		}
	}
	return b.String()
}
