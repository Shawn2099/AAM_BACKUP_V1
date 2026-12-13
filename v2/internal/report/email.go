package report

// The report mail body in the style of the PDF (W11, REPORT_DESIGN.md section 5): 600 px, table layout, inline
// styles only, no image. Each block is built here and placed by templates/layout.html.tmpl. Every value is
// escaped with html.EscapeString. The glyphs are text characters (check mark, black up-pointing triangle,
// multiplication X): the same shapes as the PDF icons, and every one is next to a word, so a black and white
// print reads the same. Outlook ignores border-radius and keeps the rest; bgcolor and background are both set.

import (
	"fmt"
	"html"
	"html/template"
	"strings"
)

const (
	emAccent = "#1b4f8f"
	emMuted  = "#4a5a6e"
	emBody   = "#1c2733"
	emLine   = "#d5dde8"
	emFont   = "'Segoe UI',Arial,Helvetica,sans-serif"
)

type emPal struct{ fill, text, border string }

func emailPalette(l Level) emPal {
	switch l {
	case LevelOK:
		return emPal{"#e4f4ec", "#0b6b3f", "#9fd3b7"}
	case LevelWarn:
		return emPal{"#fff1cc", "#7a3b00", "#e8c566"}
	case LevelError:
		return emPal{"#fdecea", "#b3261e", "#eba59f"}
	}
	return emPal{"#f1f3f6", "#647180", "#c5cdd8"}
}

// glyph is the text mark of a level: check mark, triangle, X, dash.
func glyph(l Level) string {
	switch l {
	case LevelOK:
		return "✓"
	case LevelWarn:
		return "▲"
	case LevelError:
		return "✕"
	}
	return "–"
}

func esc(s string) string { return html.EscapeString(s) }

// emailFuncs are the block builders the layout template calls.
var emailFuncs = template.FuncMap{
	"emHeader":       emHeader,
	"emVerdict":      emVerdict,
	"emKPIs":         emKPIs,
	"emDestinations": emDestinations,
	"emLegend":       emLegend,
	"emProblems":     emProblems,
	"emOff":          emOff,
	"emExceptions":   emExceptions,
	"emPeople":       emPeople,
	"emButton":       emButton,
	"emFooter":       emFooter,
}

func emHeading(title string) string {
	return `<tr><td style="padding:22px 24px 8px 24px;font-family:` + emFont + `;font-size:16px;font-weight:bold;color:` + emAccent +
		`;">` + esc(title) + `</td></tr>`
}

func emHeader(m Model) template.HTML {
	title := pdfHeaderTitle(m)
	title = strings.TrimPrefix(title, "AAM Backup ")
	return template.HTML(`<tr><td bgcolor="` + emAccent + `" style="background:` + emAccent + `;padding:20px 24px;border-radius:12px 12px 0 0;font-family:` + emFont + `;color:#ffffff;">` +
		`<div style="font-size:13px;color:#d6e4f5;">AAM Backup</div>` +
		`<div style="font-size:22px;font-weight:bold;line-height:28px;">` + esc(title+", "+periodTitle(m)) + `</div>` +
		`<div style="font-size:14px;color:#d6e4f5;margin-top:2px;">` + esc(m.FirmName) + `</div></td></tr>`)
}

func emVerdict(m Model) template.HTML {
	l := verdictLevel(m)
	pal := emailPalette(l)
	var b strings.Builder
	b.WriteString(`<tr><td style="padding:18px 24px 0 24px;"><table role="presentation" width="100%" cellpadding="0" cellspacing="0" bgcolor="` + pal.fill + `" style="background:` + pal.fill +
		`;border:1px solid ` + pal.border + `;border-left:6px solid ` + pal.text + `;border-radius:10px;"><tr><td style="padding:14px 16px;font-family:` + emFont + `;color:` + pal.text + `;">`)
	b.WriteString(`<div style="font-size:22px;font-weight:bold;line-height:28px;"><span style="font-size:18px;">` + glyph(l) + `</span> ` + esc(string(m.Badge)) + `</div>`)
	sentence := verdict(m)
	if m.NoBackups {
		sentence = reasonNoBackups
	}
	b.WriteString(`<div style="font-size:15px;font-weight:bold;margin-top:2px;">` + esc(sentence) + `</div>`)
	for _, reason := range m.BadgeReasons {
		if m.NoBackups && reason == reasonNoBackups {
			continue
		}
		b.WriteString(`<div style="font-size:13px;line-height:19px;margin-top:3px;">&bull; ` + esc(reason) + `</div>`)
	}
	if m.NoBackups {
		card := noBackup(m)
		sub := func(title string, lines []string) {
			b.WriteString(`<div style="font-size:13px;font-weight:bold;margin-top:10px;">` + esc(title) + `</div>`)
			for _, ln := range lines {
				b.WriteString(`<div style="font-size:13px;line-height:19px;">` + esc(ln) + `</div>`)
			}
		}
		sub("What Happened", card.What)
		sub("Is Your Data At Risk?", card.Risk)
		sub("What To Do", []string{"Contact Support now."})
		b.WriteString(`<div style="font-size:12px;margin-top:10px;">Fault Code AAM-RPT-01</div>`)
	}
	b.WriteString(`</td></tr></table></td></tr>`)
	return template.HTML(b.String())
}

func emKPIs(m Model) template.HTML {
	var b strings.Builder
	b.WriteString(`<tr><td style="padding:14px 24px 0 24px;"><table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr>`)
	for i, k := range kpis(m) {
		if i > 0 {
			b.WriteString(`<td width="8" style="font-size:0;line-height:0;">&nbsp;</td>`)
		}
		b.WriteString(`<td width="24%" valign="top" bgcolor="#f7f9fc" style="background:#f7f9fc;border:1px solid #cfd8e4;border-radius:10px;padding:10px 10px;font-family:` + emFont + `;">`)
		b.WriteString(`<div style="font-size:11px;color:` + emMuted + `;">` + esc(k.Label) + `</div>`)
		b.WriteString(`<div style="font-size:21px;font-weight:bold;color:` + emAccent + `;line-height:27px;">` + esc(k.Value))
		if k.Unit != "" {
			b.WriteString(` <span style="font-size:12px;font-weight:normal;color:` + emMuted + `;">` + esc(k.Unit) + `</span>`)
		}
		b.WriteString(`</div><div style="font-size:11px;color:` + emMuted + `;line-height:15px;">` + esc(k.Note) + `</div></td>`)
	}
	b.WriteString(`</tr></table></td></tr>`)
	return template.HTML(b.String())
}

// emStrip is the nights of one destination as one table row of coloured cells, each with a glyph.
func emStrip(m Model, t TargetSummary, monthly bool) string {
	cells := stripCells(m, t.Target)
	if len(cells) == 0 {
		return ""
	}
	width, glyphSize, spacing := 32, 14, 2
	if monthly {
		width, glyphSize, spacing = 16, 11, 1
	}
	var b strings.Builder
	b.WriteString(`<table role="presentation" cellpadding="0" cellspacing="` + fmt.Sprint(spacing) + `" style="margin:6px 0 4px 0;"><tr>`)
	for _, c := range cells {
		pal := emailPalette(nightLevel(c.Night.State))
		top := c.Letter
		if monthly {
			top = fmt.Sprint(c.Day)
		}
		topSize := 9
		if monthly {
			topSize = 8
		}
		b.WriteString(fmt.Sprintf(`<td width="%d" align="center" bgcolor="%s" style="background:%s;border:1px solid %s;border-radius:5px;padding:3px 0;font-family:%s;color:%s;text-align:center;">`+
			`<div style="font-size:%dpx;line-height:%dpx;font-weight:bold;">%s</div><div style="font-size:%dpx;line-height:%dpx;font-weight:bold;">%s</div></td>`,
			width, pal.fill, pal.fill, pal.border, emFont, pal.text, topSize, topSize+3, esc(top), glyphSize, glyphSize+4, glyph(nightLevel(c.Night.State))))
	}
	b.WriteString(`</tr></table>`)
	return b.String()
}

func emChip(l Level, word string) string {
	pal := emailPalette(l)
	return `<span style="display:inline-block;background:` + pal.fill + `;color:` + pal.text + `;border:1px solid ` + pal.border +
		`;border-radius:9px;padding:1px 8px;font-size:11px;font-weight:bold;white-space:nowrap;">` + glyph(l) + ` ` + esc(word) + `</span>`
}

func emRow(key, val, note string) string {
	s := `<tr><td valign="top" style="padding:3px 8px 3px 0;font-size:12px;color:` + emMuted + `;white-space:nowrap;">` + esc(key) + `</td><td align="right" valign="top" style="padding:3px 0;font-size:12px;font-weight:bold;color:` + emBody + `;">` + esc(val)
	if note != "" {
		s += `<div style="font-size:11px;font-weight:normal;color:` + emMuted + `;">` + esc(note) + `</div>`
	}
	return s + `</td></tr>`
}

func emCard(m Model, t TargetSummary, monthly bool) string {
	lvl := targetLevel(m, t)
	var b strings.Builder
	b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="border:1px solid #cfd8e4;border-radius:10px;font-family:` + emFont + `;">`)
	b.WriteString(`<tr><td bgcolor="#eef3f9" style="background:#eef3f9;padding:8px 12px;border-radius:10px 10px 0 0;"><table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr>` +
		`<td style="font-size:15px;font-weight:bold;color:` + emAccent + `;">` + esc(headName(t.Target)) + `</td><td align="right">` + emChip(lvl, levelBadgeWord(lvl)) + `</td></tr></table></td></tr>`)
	b.WriteString(`<tr><td style="padding:8px 12px 10px 12px;">`)
	var tags []string
	if t.ManualOnly {
		tags = append(tags, "Manual Only")
	}
	if t.FirstUpload {
		tags = append(tags, "First Backup Not Finished")
	}
	if len(tags) > 0 {
		b.WriteString(`<div style="margin-bottom:4px;">`)
		for _, tag := range tags {
			b.WriteString(`<span style="display:inline-block;background:#f1f3f6;color:` + emMuted + `;border:1px solid #c5cdd8;border-radius:8px;padding:0 7px;font-size:11px;font-weight:bold;margin-right:4px;">` + esc(tag) + `</span>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`<div style="font-size:11px;color:` + emMuted + `;">Nights, ` + esc(periodTitle(m)) + `</div>`)
	b.WriteString(emStrip(m, t, monthly))
	if why := noNightsWhy(t); why != "" {
		b.WriteString(`<div style="font-size:11px;color:` + emMuted + `;margin-bottom:4px;">` + esc(why) + `</div>`)
	}
	b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0">`)
	for _, row := range (&pdfR{}).targetRows(t) {
		for i, ln := range row.lines {
			key := row.key
			if i > 0 {
				key = ""
			}
			b.WriteString(emRow(key, ln[0], ln[1]))
		}
	}
	b.WriteString(`</table></td></tr></table>`)
	return b.String()
}

func emDestinations(m Model) template.HTML {
	var b strings.Builder
	b.WriteString(emHeading("Destinations"))
	if len(m.Targets) == 0 {
		b.WriteString(`<tr><td style="padding:0 24px;font-family:` + emFont + `;font-size:13px;color:` + emMuted + `;">No destination is turned on.</td></tr>`)
		return template.HTML(b.String())
	}
	monthly := m.Kind == KindMonthly
	b.WriteString(`<tr><td style="padding:0 24px;"><table role="presentation" width="100%" cellpadding="0" cellspacing="0">`)
	if monthly || len(m.Targets) == 1 {
		for i, t := range m.Targets {
			if i > 0 {
				b.WriteString(`<tr><td style="height:10px;font-size:0;line-height:0;">&nbsp;</td></tr>`)
			}
			b.WriteString(`<tr><td>` + emCard(m, t, monthly) + `</td></tr>`)
		}
	} else {
		b.WriteString(`<tr>`)
		for i, t := range m.Targets {
			if i > 0 {
				b.WriteString(`<td width="12" style="font-size:0;line-height:0;">&nbsp;</td>`)
			}
			b.WriteString(`<td width="49%" valign="top">` + emCard(m, t, false) + `</td>`)
		}
		b.WriteString(`</tr>`)
	}
	b.WriteString(`</table></td></tr>`)
	return template.HTML(b.String())
}

func emLegend(m Model) template.HTML {
	items := []struct {
		l Level
		s string
	}{{LevelOK, "Safe"}, {LevelWarn, "Some Files Skipped"}, {LevelError, "Did Not Run Or Failed"}, {LevelOff, "No Night Due"}}
	var parts []string
	for _, it := range items {
		pal := emailPalette(it.l)
		parts = append(parts, `<span style="color:`+pal.text+`;font-weight:bold;">`+glyph(it.l)+`</span> `+esc(it.s))
	}
	tail := ". Each cell is one night, from Monday to Sunday."
	if m.Kind == KindMonthly {
		tail = ". Each cell is one night, with the day of the month on top."
	}
	return template.HTML(`<tr><td style="padding:10px 24px 0 24px;font-family:` + emFont + `;font-size:11px;color:` + emMuted + `;">` +
		strings.Join(parts, " &nbsp;&nbsp; ") + esc(tail) + `</td></tr>`)
}

func emProblems(m Model) template.HTML {
	var b strings.Builder
	b.WriteString(emHeading("Open Problems"))
	if len(m.OpenFaults)+len(m.OpenDecisions) == 0 {
		pal := emailPalette(LevelOK)
		b.WriteString(`<tr><td style="padding:0 24px;"><table role="presentation" width="100%" cellpadding="0" cellspacing="0" bgcolor="` + pal.fill + `" style="background:` + pal.fill + `;border:1px solid ` + pal.border +
			`;border-radius:10px;"><tr><td style="padding:10px 14px;font-family:` + emFont + `;font-size:13px;font-weight:bold;color:` + pal.text + `;">` + glyph(LevelOK) + ` No open problems.</td></tr></table></td></tr>`)
		return template.HTML(b.String())
	}
	l := problemLevel(m)
	pal := emailPalette(l)
	row := func(head, body string) {
		b.WriteString(`<tr><td style="padding:0 24px 8px 24px;"><table role="presentation" width="100%" cellpadding="0" cellspacing="0" bgcolor="` + pal.fill + `" style="background:` + pal.fill +
			`;border:1px solid ` + pal.border + `;border-left:6px solid ` + pal.text + `;border-radius:10px;"><tr><td style="padding:10px 14px;font-family:` + emFont + `;font-size:13px;line-height:19px;color:` + emBody + `;">` +
			`<div style="font-weight:bold;color:` + pal.text + `;">` + glyph(l) + ` ` + esc(head) + `</div>`)
		if strings.TrimSpace(body) != "" {
			b.WriteString(`<div>` + esc(strings.TrimSpace(body)) + `</div>`)
		}
		b.WriteString(`</td></tr></table></td></tr>`)
	}
	for _, o := range m.OpenDecisions {
		head, body := openLines(o, true)
		row(head, body)
	}
	for _, o := range m.OpenFaults {
		head, body := openLines(o, false)
		row(head, body)
	}
	return template.HTML(b.String())
}

func emOff(m Model) template.HTML {
	if len(m.OffTargets) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(emHeading("Turned Off"))
	for _, off := range m.OffTargets {
		b.WriteString(`<tr><td style="padding:0 24px 8px 24px;"><table role="presentation" width="100%" cellpadding="0" cellspacing="0" bgcolor="#f1f3f6" style="background:#f1f3f6;border:1px dashed #c5cdd8;border-radius:10px;">` +
			`<tr><td style="padding:10px 14px;font-family:` + emFont + `;font-size:13px;color:` + emMuted + `;">` + esc(offLine(off.Label, off.Since)) + `</td></tr></table></td></tr>`)
	}
	return template.HTML(b.String())
}

// emTable is a table with a header row. Rows are already escaped html cells.
func emTable(heads []string, widths []string, rows [][]string) string {
	var b strings.Builder
	b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="border-collapse:collapse;border:1px solid #cfd8e4;font-family:` + emFont + `;font-size:12px;color:` + emBody + `;"><tr bgcolor="#eef3f9" style="background:#eef3f9;">`)
	for i, h := range heads {
		b.WriteString(`<th align="left" width="` + widths[i] + `" style="padding:7px 8px;font-size:12px;color:` + emAccent + `;">` + esc(h) + `</th>`)
	}
	b.WriteString(`</tr>`)
	for i, row := range rows {
		bg := "#ffffff"
		if i%2 == 0 {
			bg = "#fafbfd"
		}
		b.WriteString(`<tr bgcolor="` + bg + `" style="background:` + bg + `;border-top:1px solid #e3e8ef;">`)
		for _, c := range row {
			b.WriteString(`<td valign="top" style="padding:7px 8px;">` + c + `</td>`)
		}
		b.WriteString(`</tr>`)
	}
	b.WriteString(`</table>`)
	return b.String()
}

func emExceptions(m Model) template.HTML {
	var b strings.Builder
	b.WriteString(emHeading("Backups And Weekly Checks That Need Attention"))
	if len(m.Exceptions) == 0 {
		b.WriteString(`<tr><td style="padding:0 24px;font-family:` + emFont + `;font-size:13px;color:` + emMuted + `;">AAM Backup found no problems in this period.</td></tr>`)
		return template.HTML(b.String())
	}
	var rows [][]string
	for _, e := range m.Exceptions {
		l := LevelWarn
		if e.Action {
			l = LevelError
		}
		rows = append(rows, []string{`<span style="white-space:nowrap;">` + esc(dayText(e.Date)) + `</span>`, esc(exceptionDest(e)), emChip(l, e.StatusLabel), esc(exceptionProblem(e))})
	}
	b.WriteString(`<tr><td style="padding:0 24px;">` + emTable([]string{"Date", "Destination", "Status", "Problem"}, []string{"88", "100", "180", "184"}, rows) + `</td></tr>`)
	return template.HTML(b.String())
}

func emPeople(m Model) template.HTML {
	rows, more := peopleRows(m)
	if len(rows) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(emHeading("Who Did What"))
	var trs [][]string
	for _, a := range rows {
		trs = append(trs, []string{esc(htmlTime(a.At)), esc(a.Who), esc(a.What)})
	}
	b.WriteString(`<tr><td style="padding:0 24px;">` + emTable([]string{"Date And Time", "Person", "Action"}, []string{"140", "90", "322"}, trs))
	if more > 0 {
		s := peopleMoreText(more)
		if m.Kind == KindWeekly {
			s = fmt.Sprintf("and %d more", more)
		}
		b.WriteString(`<div style="font-family:` + emFont + `;font-size:12px;color:` + emMuted + `;margin-top:6px;">` + esc(s) + `</div>`)
	}
	b.WriteString(`</td></tr>`)
	return template.HTML(b.String())
}

func emButton(m Model) template.HTML {
	link := statusLink(m.DashboardURL)
	var b strings.Builder
	if link != "" {
		b.WriteString(`<tr><td align="center" style="padding:24px 24px 6px 24px;"><table role="presentation" cellpadding="0" cellspacing="0"><tr><td align="center" bgcolor="` + emAccent + `" style="background:` + emAccent + `;border-radius:8px;">` +
			`<a href="` + esc(link) + `" style="display:inline-block;padding:11px 26px;font-family:` + emFont + `;font-size:15px;font-weight:bold;color:#ffffff;text-decoration:none;">Open The Dashboard</a></td></tr></table></td></tr>`)
	}
	note := "The PDF report and the CSV of every backup are attached."
	if m.WeeklyReportOn {
		note += " You get the weekly report each Monday morning. If it does not come, contact support."
	}
	b.WriteString(`<tr><td align="center" style="padding:6px 36px 18px 36px;font-family:` + emFont + `;font-size:12px;line-height:18px;color:` + emMuted + `;">` + esc(note) + `</td></tr>`)
	return template.HTML(b.String())
}

func emFooter(m Model) template.HTML {
	var b strings.Builder
	b.WriteString(`<tr><td style="border-top:1px solid ` + emLine + `;padding:14px 24px 18px 24px;font-family:` + emFont + `;font-size:12px;line-height:18px;color:` + emMuted + `;">`)
	b.WriteString(`<div>` + esc(mailSummary(m)) + `</div>`)
	made := "AAM Backup made this report at " + htmlTime(m.GeneratedAt)
	if h := serverName(m.DashboardURL); h != "" {
		made += " on " + h
	}
	made += ". AAM Backup version " + m.AppVersion + "."
	b.WriteString(`<div>` + esc(made) + `</div>`)
	if link := statusLink(m.DashboardURL); link != "" {
		b.WriteString(`<div>Dashboard: <a href="` + esc(link) + `" style="color:` + emAccent + `;">` + esc(link) + `</a></div>`)
	}
	b.WriteString(`</td></tr>`)
	return template.HTML(b.String())
}
