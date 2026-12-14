package notify

import (
	"strings"
	"testing"

	"aam/internal/config"
)

// The dashboard address in reports and mails uses the full DNS host name, not the 15 character NetBIOS name.
func TestDashboardURLUsesDNSHostName(t *testing.T) {
	old := defaultHostname
	defer func() { defaultHostname = old }()
	defaultHostname = func() (string, error) { return "innovizta-server.example.local", nil }
	cfg := &config.Config{}
	cfg.Dashboard.Listen = "0.0.0.0:8443"
	got := DashboardURL(cfg, URLEnv{
		LookupHost: func(string) ([]string, error) { return []string{"10.0.0.5"}, nil },
	})
	if want := "https://innovizta-server.example.local:8443"; got != want {
		t.Fatalf("DashboardURL = %q, want %q", got, want)
	}
	if strings.Contains(got, "INNOVIZTA-SERVE:") {
		t.Fatalf("short name in %q", got)
	}
}
