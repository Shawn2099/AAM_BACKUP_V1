package setup

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"aam/internal/winsys"
)

// FirewallName returns the firewall rule name and parsed TCP port from listen address.
func FirewallName(listen string) (string, int, error) {
	if listen == "" {
		return winsys.FirewallRule, 8443, nil
	}
	_, portStr, err := net.SplitHostPort(listen)
	if err != nil {
		return "", 0, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("invalid port %q", portStr)
	}
	return winsys.FirewallRule, port, nil
}

// FirewallWarning is the install report's warning when the dashboard's firewall rule could not be made (B5,
// P197: the install goes on).
func FirewallWarning(listen string) string {
	port := 8443
	if _, p, err := FirewallName(listen); err == nil {
		port = p
	}
	return fmt.Sprintf("Setup could not make the firewall rule. Other computers can fail to open the dashboard. Add an inbound rule for TCP port %d.", port)
}

// EnsureFirewall creates or replaces the inbound local-subnet firewall rule to match listen port.
func EnsureFirewall(ctx context.Context, w WinOps, listen string) error {
	name, port, err := FirewallName(listen)
	if err != nil {
		return err
	}
	portStr := strconv.Itoa(port)
	info, err := w.QueryFirewall(name)
	if err == nil && info.Exists && info.Enabled && strings.EqualFold(info.Protocol, "TCP") && info.LocalPort == portStr && strings.EqualFold(info.RemoteIP, "LocalSubnet") {
		return nil
	}
	if err == nil && info.Exists {
		_ = RemoveFirewall(ctx, w)
	}
	res := w.RunSystemTool(ctx, "netsh", winsys.FirewallAddArgv(name, port), 15*time.Second)
	if res.SpawnErr != nil {
		return res.SpawnErr
	}
	if res.Exit != 0 {
		return fmt.Errorf("netsh add rule exit %d: %s", res.Exit, res.Stderr)
	}
	return nil
}

// RemoveFirewall removes the AAM dashboard firewall rule.
func RemoveFirewall(ctx context.Context, w WinOps) error {
	res := w.RunSystemTool(ctx, "netsh", winsys.FirewallDeleteArgv(winsys.FirewallRule), 15*time.Second)
	if res.SpawnErr != nil {
		return res.SpawnErr
	}
	return nil
}
