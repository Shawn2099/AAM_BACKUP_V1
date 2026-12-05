package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"aam/internal/core/faults"
)

// Every text in double quotes in a fault (What, Risk, Steps) names a button or a label of the dashboard.
// It must exist in the dashboard source, or the reader looks for a button that is not there.
func TestFaultCatalogQuotedNamesExistOnDashboard(t *testing.T) {
	var corpus strings.Builder
	for _, f := range []string{"prompts.go", "h_settings.go", "h_check.go", "h_decisions.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		corpus.Write(b)
	}
	tpl, _ := filepath.Glob(filepath.Join("templates", "*.html"))
	for _, f := range tpl {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		corpus.Write(b)
	}
	have := strings.ReplaceAll(corpus.String(), `\"`, `"`)
	q := regexp.MustCompile(`"([A-Z][^"]{2,80})"`)
	for _, f := range faults.All() {
		texts := append([]string{f.What, f.Risk}, f.Steps...)
		for _, txt := range texts {
			for _, m := range q.FindAllStringSubmatch(txt, -1) {
				if !strings.Contains(have, m[1]) {
					t.Errorf("%s quotes %q: no such button or label on the dashboard", f.Code, m[1])
				}
			}
		}
	}
}
