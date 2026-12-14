package winsys

import "testing"

func TestPickDNSName(t *testing.T) {
	cases := []struct{ computer, fqdn, want string }{
		{"INNOVIZTA-SERVE", "INNOVIZTA-SERVER", "INNOVIZTA-SERVER"},
		{"INNOVIZTA-SERVE", "innovizta-server.corp.local", "innovizta-server.corp.local"},
		{"PC1", "", "PC1"},
		{"PC1", "  ", "PC1"},
	}
	for _, c := range cases {
		if got := PickDNSName(c.computer, c.fqdn); got != c.want {
			t.Errorf("PickDNSName(%q,%q) = %q, want %q", c.computer, c.fqdn, got, c.want)
		}
	}
}
