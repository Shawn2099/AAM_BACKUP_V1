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
	"github.com/johnfercher/maroto/v2/pkg/consts/fontstyle"
	"github.com/johnfercher/maroto/v2/pkg/consts/pagesize"
	"github.com/johnfercher/maroto/v2/pkg/props"

	"aam/internal/buildinfo"
)

// RenderPDF renders m as an A4 portrait PDF using maroto/v2's built-in default font (16 s6.9).
// Page 1 shows the firm, period, badge, key target numbers, open decisions and mail line.
// Page 2 (and any overflow pages) shows the daily timeline and exceptions.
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

	// Page 1: summary.
	p1 := page.New()
	p1.Add(
		row.New(10).Add(
			text.NewCol(12, pdfSafe(pdfHeaderTitle(m)), props.Text{
				Size:  16,
				Style: fontstyle.Bold,
			}),
		),
		row.New(7).Add(
			text.NewCol(12, pdfSafe(fmt.Sprintf("%s  |  Period: %s (%s)", m.FirmName, m.Period.ID(), pdfKindLabel(m.Kind))), props.Text{
				Size:  10,
				Color: &props.Color{Red: 80, Green: 80, Blue: 80},
			}),
		),
		row.New(9).Add(
			text.NewCol(12, pdfSafe("Status: "+string(m.Badge)), props.Text{
				Size:  13,
				Style: fontstyle.Bold,
				Color: pdfBadgeColor(m.Badge),
			}),
		),
	)
	for _, reason := range m.BadgeReasons {
		p1.Add(row.New(6).Add(
			text.NewCol(12, pdfSafe("  - "+reason), props.Text{Size: 9}),
		))
	}

	p1.Add(row.New(4).Add(col.New(12)))
	p1.Add(row.New(8).Add(
		text.NewCol(12, "Destination summary", props.Text{Size: 12, Style: fontstyle.Bold}),
	))
	for _, tgt := range m.Targets {
		label := tgt.Label
		if tgt.ManualOnly {
			label += " (manual only)"
		}
		p1.Add(row.New(7).Add(
			text.NewCol(4, pdfSafe(label), props.Text{Size: 10, Style: fontstyle.Bold}),
			text.NewCol(4, pdfSafe(fmt.Sprintf("Good nights: %d / %d", tgt.NightsGood, tgt.NightsTotal)), props.Text{Size: 10}),
			text.NewCol(4, pdfSafe("Last check: "+pdfCheckLabel(tgt.LastChecks)), props.Text{Size: 10}),
		))
		if len(tgt.Data) > 0 {
			var parts []string
			for _, d := range tgt.Data {
				if d.Bytes != nil {
					parts = append(parts, fmt.Sprintf("%s: %d files (%s)", d.FY, d.Files, pdfHumanBytes(*d.Bytes)))
				} else {
					parts = append(parts, fmt.Sprintf("%s: %d files", d.FY, d.Files))
				}
			}
			p1.Add(row.New(6).Add(
				text.NewCol(12, pdfSafe("  Protected data: "+strings.Join(parts, "; ")), props.Text{Size: 9}),
			))
		}
	}

	for _, off := range m.OffTargets {
		line := "The " + off.Label + " is turned off"
		if off.Since != nil {
			line += " since " + htmlTime(*off.Since)
		}
		p1.Add(row.New(7).Add(
			text.NewCol(12, pdfSafe(line+". AAM Backup does not make backups or checks."), props.Text{Size: 10}),
		))
	}

	if len(m.OpenFaults) > 0 {
		p1.Add(row.New(4).Add(col.New(12)))
		p1.Add(row.New(8).Add(
			text.NewCol(12, "Open problems", props.Text{Size: 12, Style: fontstyle.Bold}),
		))
		for _, of := range m.OpenFaults {
			line := "- " + of.Title
			if of.Code != "" {
				line += " (" + of.Code + ")"
			}
			if of.Target != "" {
				line += ", " + of.Target
			}
			if of.FY != "" {
				line += ", " + of.FY
			}
			p1.Add(row.New(6).Add(
				text.NewCol(12, pdfSafe(line+", open since "+htmlTime(of.Since)), props.Text{Size: 9}),
			))
		}
	}

	p1.Add(row.New(4).Add(col.New(12)))
	p1.Add(row.New(8).Add(
		text.NewCol(12, "Open decisions", props.Text{Size: 12, Style: fontstyle.Bold}),
	))
	if len(m.OpenDecisions) == 0 {
		p1.Add(row.New(6).Add(text.NewCol(12, "None.", props.Text{Size: 9})))
	} else {
		for _, od := range m.OpenDecisions {
			p1.Add(row.New(6).Add(
				text.NewCol(12, pdfSafe(fmt.Sprintf("- [%s] %s (%s %s)", od.Code, od.Title, od.Target, od.FY)), props.Text{Size: 9}),
			))
		}
	}

	p1.Add(row.New(4).Add(col.New(12)))
	p1.Add(row.New(8).Add(
		text.NewCol(12, "Email delivery", props.Text{Size: 12, Style: fontstyle.Bold}),
	))
	p1.Add(row.New(6).Add(
		text.NewCol(12, pdfSafe(m.Mail.Text), props.Text{Size: 9}),
	))

	// Page 2: timeline and exceptions.
	p2 := page.New()
	p2.Add(row.New(8).Add(
		text.NewCol(12, "Timeline", props.Text{Size: 12, Style: fontstyle.Bold}),
	))
	if len(m.Timeline) == 0 {
		p2.Add(row.New(6).Add(text.NewCol(12, "No days in period.", props.Text{Size: 9})))
	} else {
		// Header row
		hdrCols := []int{3}
		_ = hdrCols
		p2.Add(row.New(6).Add(
			text.NewCol(3, "Date", props.Text{Size: 9, Style: fontstyle.Bold}),
			text.NewCol(9, "Destinations", props.Text{Size: 9, Style: fontstyle.Bold}),
		))
		for _, day := range m.Timeline {
			var cells []string
			for _, tgt := range m.Targets {
				v := day.Cells[tgt.Target]
				if v == "" {
					v = noNightCell
				}
				cells = append(cells, fmt.Sprintf("%s: %s", tgt.Label, v))
			}
			p2.Add(row.New(5).Add(
				text.NewCol(3, pdfSafe(day.Date), props.Text{Size: 8}),
				text.NewCol(9, pdfSafe(strings.Join(cells, "  |  ")), props.Text{Size: 8}),
			))
		}
	}

	p2.Add(row.New(4).Add(col.New(12)))
	p2.Add(row.New(8).Add(
		text.NewCol(12, "Runs and weekly checks that need attention", props.Text{Size: 12, Style: fontstyle.Bold}),
	))
	if len(m.Exceptions) == 0 {
		p2.Add(row.New(6).Add(text.NewCol(12, "AAM Backup found no problems in this period.", props.Text{Size: 9})))
	} else {
		for _, ex := range m.Exceptions {
			p2.Add(row.New(6).Add(
				text.NewCol(12, pdfSafe(fmt.Sprintf("%s  %s %s  [%s] %s: %s", ex.Date, ex.Target, ex.FY, ex.StatusLabel, ex.Code, ex.Title)), props.Text{Size: 8}),
			))
		}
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
		return "AAM Backup Monthly Backup Report"
	}
	return "AAM Backup Weekly Backup Report"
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

func pdfCheckLabel(lines []CheckLine) string {
	if len(lines) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(lines))
	for _, l := range lines {
		parts = append(parts, fmt.Sprintf("%s %s (%s)", l.FY, l.Label, l.At.In(buildinfo.IST()).Format("2006-01-02")))
	}
	return strings.Join(parts, "; ")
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
				lastCheck = l.At.In(buildinfo.IST()).Format("2006-01-02")
			}
		}
	}
	ver := m.AppVersion
	if ver == "" {
		ver = buildinfo.Version
	}
	return fmt.Sprintf("%s  |  %s  |  %s  |  last check %s", m.FirmName, server, ver, lastCheck)
}

func pdfHumanBytes(b int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.1f GB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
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
