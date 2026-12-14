package report

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDesign_WriteSamples writes a PDF and the mail body of every design scenario into AAM_REPORT_SAMPLE_DIR
// (names weekly_good, monthly_mockup, ...), to look at the layout. Skipped when the variable is empty.
func TestDesign_WriteSamples(t *testing.T) {
	dir := os.Getenv("AAM_REPORT_SAMPLE_DIR")
	if dir == "" {
		t.Skip("AAM_REPORT_SAMPLE_DIR is not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, in := range designScenarios() {
		m := Build(in)
		pdf, err := RenderPDF(m)
		if err != nil {
			t.Fatalf("%s: RenderPDF: %v", name, err)
		}
		html, err := RenderHTML(m)
		if err != nil {
			t.Fatalf("%s: RenderHTML: %v", name, err)
		}
		for ext, body := range map[string][]byte{".pdf": pdf, ".html": []byte(html)} {
			if err := os.WriteFile(filepath.Join(dir, name+ext), body, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
