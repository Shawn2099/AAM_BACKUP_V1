package report

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWriteReportEmailSamples writes the report email body of sample inputs into
// AAM_EMAIL_SAMPLES_DIR, for looking at the layout. Skipped when the variable is empty.
func TestWriteReportEmailSamples(t *testing.T) {
	dir := os.Getenv("AAM_EMAIL_SAMPLES_DIR")
	if dir == "" {
		t.Skip("set AAM_EMAIL_SAMPLES_DIR to write email samples")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	monthly := htmlRichInput()
	monthly.Kind = KindMonthly
	monthly.Period = htmlTestMonthly()
	inputs := map[string]Input{"report_weekly": htmlRichInput(), "report_monthly": monthly, "report_empty": htmlEmptyInput()}
	for name, in := range inputs {
		m := Build(in)
		m.DashboardURL = "https://mainserver:8443"
		out, err := RenderHTML(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".html"), []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
