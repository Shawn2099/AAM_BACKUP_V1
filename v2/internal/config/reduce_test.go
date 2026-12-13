package config

import (
	"strings"
	"testing"
)

func TestReduceForLog(t *testing.T) {
	cases := []struct{ key, in, want string }{
		{"notifications.healthcheck_url", "https://hc-ping.com/abc-secret-token", "https://hc-ping.com/<redacted>"},
		{"notifications.healthcheck_url", "", ""},
		{"network.proxy", "http://user:pw@proxy.example:3128", "http://proxy.example:3128 (credentials removed)"},
		{"network.proxy", "proxy.example:3128", "proxy.example:3128"},
		{"firm_name", "https://x/y", "https://x/y"},
	}
	for _, c := range cases {
		got := ReduceForLog(c.key, c.in)
		if got != c.want {
			t.Errorf("ReduceForLog(%q,%q) = %q, want %q", c.key, c.in, got, c.want)
		}
		if strings.Contains(got, "secret-token") || strings.Contains(got, "pw@") {
			t.Errorf("secret left in %q", got)
		}
	}
}
