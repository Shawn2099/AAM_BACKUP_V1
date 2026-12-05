package report

// 2.1.1 layout (RP2, RP3): NAS first, one verdict line, human sizes. Set AAM_REPORT_SAMPLE_DIR to write sample
// HTML and PDF files of a NAS and cloud fixture to that folder.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aam/internal/store"
)

func layoutTwoTargets() Input {
	in := htmlRichInput()
	nas := in.Targets[0]
	nas.Target = "nas"
	good := modelRun(20, "scheduled", "FY26-27", "SUCCESS", ist(2026, 11, 20, 1, 0))
	good.DestFiles = htmlI64(12480)
	good.DetailJSON = `{"dest_size":{"bytes":48318382080}}`
	nas.BackupRows = []store.Run{good}
	nas.AuditRows, nas.CheckRows = nil, nil
	nas.NewestGoodPerFY = []store.Run{good}
	nas.LastGood = &good
	in.Targets = append(in.Targets, nas) // cloud first, as TargetNames lists them
	return in
}

func TestLayout_NASFirstAndHumanSizes(t *testing.T) {
	m := Build(layoutTwoTargets())
	out, err := RenderHTML(m)
	if err != nil {
		t.Fatalf("RenderHTML: %v", err)
	}
	nas, cloud := strings.Index(out, "The NAS backup"), strings.Index(out, "The cloud backup")
	if nas < 0 || cloud < 0 || nas > cloud {
		t.Errorf("NAS section at %d, cloud section at %d: want the NAS first", nas, cloud)
	}
	if !strings.Contains(out, "45.0 GB") {
		t.Errorf("report lacks the human size 45.0 GB")
	}
	if m.Targets[0].Target != "cloud" {
		t.Errorf("rendering reordered the model: first target = %q", m.Targets[0].Target)
	}
}

func TestLayout_Verdict(t *testing.T) {
	cases := []struct {
		m    Model
		want string
	}{
		{Model{Badge: BadgeProtected, Targets: []TargetSummary{{NightsTotal: 7, NightsGood: 7}}}, "All backups were good."},
		{Model{Badge: BadgeProtected}, "AAM Backup found no problem in this period."},
		{Model{Badge: BadgeProtected, OpenFaults: []OpenItem{{}}}, "1 problem is open."},
		{Model{Badge: BadgeAtRisk, BadgeReasons: []string{"a"}}, "1 problem needs your attention."},
		{Model{Badge: BadgeAttentionNeeded, BadgeReasons: []string{"a", "b"}}, "2 problems need your attention."},
		{Model{Badge: BadgeNotInstalled}, "AAM Backup was not installed in this period."},
	}
	for _, c := range cases {
		if got := verdict(c.m); got != c.want {
			t.Errorf("verdict(%s) = %q, want %q", c.m.Badge, got, c.want)
		}
	}
}

func TestLayout_NoBackupCard(t *testing.T) {
	out, err := RenderHTML(Build(htmlEmptyInput()))
	if err != nil {
		t.Fatalf("RenderHTML: %v", err)
	}
	for _, want := range []string{"No backups recorded in this period", "did not record a cloud backup in the week of 16 Nov.",
		"AAM Backup has no record of a good cloud backup.", "Call support now.", "Fault code AAM-RPT-01"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if _, err := RenderPDF(Build(htmlEmptyInput())); err != nil {
		t.Errorf("RenderPDF: %v", err)
	}
}

func TestLayout_WriteSamples(t *testing.T) {
	dir := os.Getenv("AAM_REPORT_SAMPLE_DIR")
	if dir == "" {
		t.Skip("AAM_REPORT_SAMPLE_DIR is not set")
	}
	monthly := layoutTwoTargets()
	monthly.Kind, monthly.Period = KindMonthly, htmlTestMonthly()
	for name, in := range map[string]Input{"weekly": layoutTwoTargets(), "monthly": monthly} {
		m := Build(in)
		html, err := RenderHTML(m)
		if err != nil {
			t.Fatalf("RenderHTML: %v", err)
		}
		pdf, err := RenderPDF(m)
		if err != nil {
			t.Fatalf("RenderPDF: %v", err)
		}
		for ext, body := range map[string][]byte{".html": []byte(html), ".pdf": pdf} {
			if err := os.WriteFile(filepath.Join(dir, "sample_"+name+ext), body, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
