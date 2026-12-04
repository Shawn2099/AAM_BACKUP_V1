package setup_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"aam/internal/setup"
	"aam/internal/winsys"
)

// fwPortWin is a fakeWin whose firewall rule sits on a port and records the netsh calls.
type fwPortWin struct {
	fakeWin
	port  string
	calls [][]string
}

func (f *fwPortWin) QueryFirewall(string) (winsys.FirewallRuleInfo, error) {
	return winsys.FirewallRuleInfo{Exists: true, Enabled: true, Protocol: "TCP", LocalPort: f.port, RemoteIP: "LocalSubnet"}, nil
}

func (f *fwPortWin) RunSystemTool(_ context.Context, _ string, args []string, _ time.Duration) winsys.ToolResult {
	f.calls = append(f.calls, args)
	return winsys.ToolResult{Exit: 0}
}

// TestR4_4_EnsureFirewallMovesRuleToNewPort: the rule on the old port is replaced by one on the new listen port
// (the service calls this at start with the live dashboard.listen), and an unchanged port makes no netsh call.
func TestR4_4_EnsureFirewallMovesRuleToNewPort(t *testing.T) {
	w := &fwPortWin{port: "8443"}
	if err := setup.EnsureFirewall(context.Background(), w, ":9443"); err != nil {
		t.Fatal(err)
	}
	var add string
	for _, c := range w.calls {
		if strings.Contains(strings.Join(c, " "), " add ") || (len(c) > 2 && c[2] == "add") {
			add = strings.Join(c, " ")
		}
	}
	if !strings.Contains(add, "localport=9443") {
		t.Fatalf("netsh calls %v: no add rule with localport=9443", w.calls)
	}
	same := &fwPortWin{port: "9443"}
	if err := setup.EnsureFirewall(context.Background(), same, ":9443"); err != nil {
		t.Fatal(err)
	}
	if len(same.calls) != 0 {
		t.Fatalf("unchanged port made netsh calls: %v", same.calls)
	}
}
