package setup

import (
	"context"
	"fmt"
	"net"
	"strconv"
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

// EnsureFirewall creates the inbound local-subnet firewall rule if missing.
func EnsureFirewall(ctx context.Context, w WinOps, listen string) error {
	name, port, err := FirewallName(listen)
	if err != nil {
		return err
	}
	info, err := w.QueryFirewall(name)
	if err == nil && info.Exists && info.Enabled {
		return nil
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
