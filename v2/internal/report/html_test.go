package report

import (
	stdhtml "html"
	"regexp"
	"strings"
	"testing"

	"aam/internal/core/faults"
	"aam/internal/store"
	"aam/internal/testsupport/goldens"
)

// Tests for RenderHTML (spec 16 s6.7) and Subject (spec 16 s6.6), plus the data protected rule
// (spec 16 s6.3) as the HTML section shows it. Rows: RPT-015..018 as M6-C12 assigns them
// (06_MILESTONES/M6.md), RPT-016 (data protected arithmetic, asked for in the C12 brief), and
// RPT-021 (HTML escaping, numbered in spec 16 s13; M6.md gives RPT-021 to the CSV writer, see the report).
// RPT-019 (CSV golden) and RPT-020 (CSV empty period) are not written here: csv_test.go owns the CSV rows.
// Every fixture is a plain value built here (no DB, no clock, no files). The firm name is a placeholder.
// Goldens: goldens.Compare fails when the file is missing. The golden files under testdata/ are NOT
// written by the test writer; the code writer creates them once with -update (CI!=1) after html.go
// exists, and Opus reviews them before they are frozen.
// The COMPILE-ONLY STUB at the bottom of this file is deleted by the code writer (M6-C12-C), nothing else.

const htmlTestFirm = "Test Firm"

// htmlTestMonthly is the monthly period of November 2026, as reported on 2026-12-01.
func htmlTestMonthly() Period {
	return Monthly(ist(2026, 12, 1, 8, 0))
}

func htmlStr(s string) *string { return &s }

func htmlI64(v int64) *int64 { return &v }

// htmlRichInput is a weekly report that fills every section of spec 16 s6.7: one cloud target with
// three nights (one FAILED with a catalogue code), a VERIFIED audit, an open locked decision, one
// failed mail, and data protected for one FY (102 files). The badge is ATTENTION NEEDED.
func htmlRichInput() Input {
	night1 := modelRun(1, "scheduled", "FY26-27", "SUCCESS", ist(2026, 11, 18, 1, 0))

	night2 := modelRun(2, "scheduled", "FY26-27", "FAILED", ist(2026, 11, 19, 1, 0))
	night2.FaultCode = htmlStr(faults.CodeCLD01)

	night3 := modelRun(3, "scheduled", "FY26-27", "SUCCESS", ist(2026, 11, 20, 1, 0))
	night3.DestFiles = htmlI64(100)
	night3.FilesTransferred = htmlI64(5)
	night3.FilesDeleted = htmlI64(3)

	audit := modelAudit(100, "VERIFIED", ist(2026, 11, 22, 6, 0))
	decision := modelIncident("WARNING", "locked", faults.CodeCLD03, ist(2026, 11, 19, 2, 0))

	return Input{
		Kind:           KindWeekly,
		Period:         modelPeriod(),
		FirmName:       htmlTestFirm,
		WeeklyReportOn: true,
		GeneratedAt:    ist(2026, 11, 23, 8, 0),
		AppVersion:     "test",
		Targets: []TargetInput{{
			Target:          modelTarget,
			BackupRows:      []store.Run{night1, night2, night3},
			AuditRows:       []store.Run{audit},
			CheckRows:       []store.Run{audit},
			NewestGoodPerFY: []store.Run{night3},
			LastGood:        &night3,
		}},
		OpenIncidents: []store.Incident{decision},
		Notifications: []store.Notification{
			modelMail(1, "SENT"),
			modelMail(2, "SENT"),
			modelMail(3, "FAILED_TEMP"),
		},
	}
}

// htmlEmptyInput is a weekly period with an enabled target and no rows (spec 16 s13 RPT-012).
func htmlEmptyInput() Input {
	return Input{
		Kind:        KindWeekly,
		Period:      modelPeriod(),
		FirmName:    htmlTestFirm,
		GeneratedAt: ist(2026, 11, 23, 8, 0),
		AppVersion:  "test",
		Targets:     []TargetInput{{Target: modelTarget}},
	}
}

// htmlRender runs Build and then RenderHTML, and fails the test on a render error.
func htmlRender(t *testing.T, in Input) string {
	t.Helper()
	out, err := RenderHTML(Build(in))
	if err != nil {
		t.Fatalf("RenderHTML: %v", err)
	}
	return out
}

// htmlForbiddenRE matches markup that spec 16 s6.7 and s11 forbid: scripts, images, frames, forms,
// external stylesheets, <style> blocks, event-handler attributes, javascript: URLs and CSS url().
var htmlForbiddenRE = regexp.MustCompile(`(?i)<script|<img|<iframe|<object|<embed|<form|<link|<style|\bsrc\s*=|\bon[a-z]+\s*=|javascript:|url\(`)

// htmlHrefRE captures the value of every href attribute.
var htmlHrefRE = regexp.MustCompile(`(?i)href\s*=\s*"([^"]*)"`)

// RPT-015: the subject is "[AAM Backup REPORT] <firm> - Weekly backup report <from>..<to>" or
// "... - Monthly backup report <Mon YYYY>", with "ATTENTION: " before "Weekly" or "Monthly" when the
// badge is not PROTECTED (spec 16 s6.6, 03 s7.1). The monthly prefix is EC-RPT-1 (open errata):
// s6.6 applies it to monthly too, and 03 s7.1 says only "before Weekly".
func TestRPT015_SubjectExactStrings(t *testing.T) {
	weekly := Weekly(ist(2026, 11, 23, 8, 0))
	monthly := Monthly(ist(2026, 12, 1, 8, 0))
	cases := []struct {
		name string
		m    Model
		want string
	}{
		{
			name: "weekly PROTECTED has no prefix",
			m:    Model{Kind: KindWeekly, Period: weekly, FirmName: htmlTestFirm, Badge: BadgeProtected},
			want: "[AAM Backup REPORT] Test Firm - Weekly backup report 16 Nov to 22 Nov 2026",
		},
		{
			name: "weekly ATTENTION NEEDED gets the ATTENTION prefix",
			m:    Model{Kind: KindWeekly, Period: weekly, FirmName: htmlTestFirm, Badge: BadgeAttentionNeeded},
			want: "[AAM Backup REPORT] Test Firm - Needs Attention: Weekly backup report 16 Nov to 22 Nov 2026",
		},
		{
			name: "weekly AT RISK gets the ATTENTION prefix",
			m:    Model{Kind: KindWeekly, Period: weekly, FirmName: htmlTestFirm, Badge: BadgeAtRisk},
			want: "[AAM Backup REPORT] Test Firm - Needs Attention: Weekly backup report 16 Nov to 22 Nov 2026",
		},
		{
			name: "monthly PROTECTED has no prefix",
			m:    Model{Kind: KindMonthly, Period: monthly, FirmName: htmlTestFirm, Badge: BadgeProtected},
			want: "[AAM Backup REPORT] Test Firm - Monthly backup report Nov 2026",
		},
		{
			name: "monthly ATTENTION NEEDED gets the prefix (16 s6.6; EC-RPT-1 open)",
			m:    Model{Kind: KindMonthly, Period: monthly, FirmName: htmlTestFirm, Badge: BadgeAttentionNeeded},
			want: "[AAM Backup REPORT] Test Firm - Needs Attention: Monthly backup report Nov 2026",
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			if got := Subject(c.m); got != c.want {
				t.Errorf("Subject = %q, want %q", got, c.want)
			}
		})
	}
}

// RPT-016: data protected = dest_files + files_transferred - files_deleted of the newest good row of
// each FY, NULL counts 0, floored at 0 (spec 16 s6.3). Bytes come from detail_json.dest_size.bytes
// and stay nil when that key is absent.
func TestRPT016_DataProtectedArithmetic(t *testing.T) {
	cases := []struct {
		name        string
		dest        *int64
		transferred *int64
		deleted     *int64
		detail      string
		wantFiles   int64
		wantBytes   *int64
	}{
		{"dest 100 +5 -3 is 102", htmlI64(100), htmlI64(5), htmlI64(3), "{}", 102, nil},
		{"NULL dest and NULL deleted count as 0", nil, htmlI64(4), nil, "{}", 4, nil},
		{"negative result is floored at 0", htmlI64(2), htmlI64(0), htmlI64(5), "{}", 0, nil},
		{"all NULL is 0", nil, nil, nil, "{}", 0, nil},
		{"bytes from detail dest_size.bytes", htmlI64(100), htmlI64(5), htmlI64(3),
			`{"dest_size":{"bytes":987654}}`, 102, htmlI64(987654)},
		{"dest_size without a bytes key leaves Bytes nil", htmlI64(100), htmlI64(5), htmlI64(3),
			`{"dest_size":{}}`, 102, nil},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			row := modelRun(7, "scheduled", "FY26-27", "SUCCESS", ist(2026, 11, 20, 1, 0))
			row.DestFiles = c.dest
			row.FilesTransferred = c.transferred
			row.FilesDeleted = c.deleted
			row.DetailJSON = c.detail
			in := modelHealthy()
			in.Targets[0].NewestGoodPerFY = []store.Run{row}

			m := Build(in)
			if len(m.Targets) != 1 || len(m.Targets[0].Data) != 1 {
				t.Fatalf("Data rows = %d, want 1", len(m.Targets[0].Data))
			}
			got := m.Targets[0].Data[0]
			if got.FY != "FY26-27" {
				t.Errorf("FY = %q, want FY26-27", got.FY)
			}
			if got.Files != c.wantFiles {
				t.Errorf("Files = %d, want %d", got.Files, c.wantFiles)
			}
			switch {
			case c.wantBytes == nil && got.Bytes != nil:
				t.Errorf("Bytes = %d, want nil", *got.Bytes)
			case c.wantBytes != nil && got.Bytes == nil:
				t.Errorf("Bytes = nil, want %d", *c.wantBytes)
			case c.wantBytes != nil && *got.Bytes != *c.wantBytes:
				t.Errorf("Bytes = %d, want %d", *got.Bytes, *c.wantBytes)
			}
		})
	}
}

// RPT-016: each FY keeps its own arithmetic; one FY does not leak into another.
func TestRPT016_EachFYHasItsOwnCount(t *testing.T) {
	old := modelRun(8, "scheduled", "FY25-26", "SUCCESS", ist(2026, 11, 18, 1, 0))
	old.DestFiles = htmlI64(10)
	old.FilesTransferred = htmlI64(1)
	cur := modelRun(9, "scheduled", "FY26-27", "SUCCESS", ist(2026, 11, 20, 1, 0))
	cur.DestFiles = htmlI64(50)
	cur.FilesDeleted = htmlI64(10)

	in := modelHealthy()
	in.Targets[0].NewestGoodPerFY = []store.Run{old, cur}
	m := Build(in)

	files := map[string]int64{}
	for _, d := range m.Targets[0].Data {
		files[d.FY] = d.Files
	}
	if files["FY25-26"] != 11 || files["FY26-27"] != 40 || len(files) != 2 {
		t.Errorf("Files per FY = %v, want map[FY25-26:11 FY26-27:40]", files)
	}
}

// RPT-016 (HTML): the destination card shows the count of files protected per year (16 s6.3, s6.7; W11: "Files
// protected, FY26-27: 102"), and the Data protected tile says that the size is not known when it is not.
func TestRPT016_HTMLLabelsFilesAsAboutN(t *testing.T) {
	doc := stdhtml.UnescapeString(htmlRender(t, htmlRichInput()))
	if !strings.Contains(doc, "FY26-27, size not known") {
		t.Errorf("report does not contain the tile note %q", "FY26-27, size not known")
	}
	want := "FY26-27: 102"
	if !strings.Contains(doc, want) {
		t.Errorf("report does not contain %q", want)
	}
}

// RPT-017: the weekly HTML equals testdata/golden_weekly.html (created by the code writer, see header).
func TestRPT017_WeeklyHTMLGolden(t *testing.T) {
	goldens.Compare(t, "golden_weekly.html", []byte(htmlRender(t, htmlRichInput())))
}

// RPT-017: mail-safe markup (16 s6.7, s11): no script, image, frame, form, external stylesheet,
// <style> block, event handler, javascript: URL or CSS url(). The only link is the dashboard link
// (<DashboardURL>/status); every href must end in /status and there is at most one.
func TestRPT017_MailSafeMarkupOnly(t *testing.T) {
	out := htmlRender(t, htmlRichInput())
	if bad := htmlForbiddenRE.FindString(out); bad != "" {
		t.Errorf("forbidden markup %q in report", bad)
	}
	var hrefs []string
	for _, m := range htmlHrefRE.FindAllStringSubmatch(out, -1) {
		hrefs = append(hrefs, m[1])
	}
	if len(hrefs) > 1 {
		t.Errorf("links = %d, want at most the dashboard link", len(hrefs))
	}
	for _, h := range hrefs {
		if !strings.HasSuffix(h, "/status") {
			t.Errorf("link %q is not the dashboard /status link", h)
		}
	}
}

// RPT-017: sections appear in the order of spec 16 s6.7: header, badge, per-target table,
// open decisions, exceptions, mail line, footer.
func TestRPT017_SectionOrder(t *testing.T) {
	doc := stdhtml.UnescapeString(htmlRender(t, htmlRichInput()))
	anchors := []string{
		htmlTestFirm,
		"Needs Attention",
		"cloud backup",
		"You must decide on this in the dashboard",
		"Cannot reach Google Cloud",
		"You get the weekly report each Monday morning. If it does not come, contact support.",
		"Email problems:",
	}
	last := -1
	for _, a := range anchors {
		idx := strings.Index(doc, a)
		if idx < 0 {
			t.Errorf("section text %q is not in the report", a)
			continue
		}
		if idx < last {
			t.Errorf("section text %q appears before the section above it (16 s6.7 order)", a)
		}
		last = idx
	}
}

// RPT-017: every reason of Model.BadgeReasons is listed in the report (16 s6.7 header).
func TestRPT017_EveryBadgeReasonIsListed(t *testing.T) {
	in := htmlRichInput()
	m := Build(in)
	if len(m.BadgeReasons) == 0 {
		t.Fatal("rich fixture has no badge reasons; the fixture must be ATTENTION NEEDED or AT RISK")
	}
	doc := stdhtml.UnescapeString(htmlRender(t, in))
	for _, r := range m.BadgeReasons {
		if !strings.Contains(doc, r) {
			t.Errorf("badge reason %q is not listed in the report", r)
		}
	}
}

// RPT-018: the monthly HTML equals testdata/golden_monthly.html (monthly template differs in title and timeline length).
func TestRPT018_MonthlyHTMLGolden(t *testing.T) {
	in := htmlRichInput()
	in.Kind = KindMonthly
	in.Period = htmlTestMonthly()
	goldens.Compare(t, "golden_monthly.html", []byte(htmlRender(t, in)))
}

// RPT-018: the empty-period weekly HTML equals testdata/golden_weekly_empty.html.
func TestRPT018_EmptyPeriodHTMLGolden(t *testing.T) {
	goldens.Compare(t, "golden_weekly_empty.html", []byte(htmlRender(t, htmlEmptyInput())))
}

// RPT-018 (structure): an empty period shows the AAM-RPT-01 line and the AT RISK badge (16 s6.5, s6.7).
func TestRPT018_EmptyPeriodShowsRPT01LineAndAtRisk(t *testing.T) {
	doc := stdhtml.UnescapeString(htmlRender(t, htmlEmptyInput()))
	for _, want := range []string{"AAM-RPT-01", "No backups recorded in this period", "At Risk"} {
		if !strings.Contains(doc, want) {
			t.Errorf("empty-period report does not contain %q", want)
		}
	}
}

// RPT-021 (spec 16 s13 numbers HTML escaping as RPT-021; M6.md gives RPT-021 to CSV): html/template
// escapes every value, so a firm name with markup characters is shown as text (16 s11).
func TestRPT021_HTMLEscapesFirmName(t *testing.T) {
	in := htmlRichInput()
	in.FirmName = "<b>&"
	out := htmlRender(t, in)
	if strings.Contains(out, "<b>&") {
		t.Errorf("raw firm name appears unescaped in the report")
	}
	if !strings.Contains(out, "&lt;b&gt;&amp;") {
		t.Errorf("escaped firm name &lt;b&gt;&amp; not found in the report")
	}
}

// The report footer promises the weekly report only when jobs.weekly_report is on (audit H-12).
func TestFooterWeeklyLineFollowsSetting(t *testing.T) {
	const line = "You get the weekly report each Monday morning."
	in := htmlRichInput()
	if doc := htmlRender(t, in); !strings.Contains(doc, line) {
		t.Errorf("weekly report on: the footer lacks %q", line)
	}
	in.WeeklyReportOn = false
	if doc := htmlRender(t, in); strings.Contains(doc, line) {
		t.Errorf("weekly report off: the footer still promises the weekly report")
	}
}
