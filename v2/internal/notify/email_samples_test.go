package notify

import (
	"os"
	"path/filepath"
	"testing"

	"aam/internal/config"
	"aam/internal/core/faults"
)

// TestWriteEmailSamples writes one .html and .txt sample of each alert email kind into
// AAM_EMAIL_SAMPLES_DIR, for looking at the layout. Skipped when the variable is empty.
func TestWriteEmailSamples(t *testing.T) {
	dir := os.Getenv("AAM_EMAIL_SAMPLES_DIR")
	if dir == "" {
		t.Skip("set AAM_EMAIL_SAMPLES_DIR to write email samples")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{FirmName: "Sample Firm"}
	cfg.Dashboard.PublicURL = "https://mainserver:8443"
	runID := int64(42)
	vars := map[string]string{"target": "nas", "fy": "FY26-27", "last_good": "30 Nov 2026 22:10"}
	for _, s := range []struct {
		name, kind string
		critical   bool
		reminder   string
		first      string
	}{
		{name: "action", kind: "ACTION", reminder: "Reminder: this problem is still open.", first: "2026-12-01T21:45:00+05:30"},
		{name: "critical", kind: "ACTION", critical: true},
		{name: "warning", kind: "WARNING"},
		{name: "info", kind: "INFO"},
		{name: "resolved", kind: "RESOLVED", first: "2026-12-01T21:45:00+05:30"},
	} {
		m := composeAlertMail(cfg, URLEnv{}, "alerts", s.kind, s.critical, faults.CodeNAS02, vars, "nas", "FY26-27", &runID, s.reminder, s.first, "", nil, alertExtra{OpenFor: "3 days 1 hour"})
		for ext, body := range map[string]string{".html": m.HTML, ".txt": m.Text} {
			if err := os.WriteFile(filepath.Join(dir, s.name+ext), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
