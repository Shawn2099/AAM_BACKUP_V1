//go:build windows

package winsys

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RegisterTask creates or updates a scheduled task from spec via schtasks /create /xml.
func RegisterTask(spec TaskSpec) error {
	if spec.TempDir == "" {
		spec.TempDir = os.TempDir()
	}
	if err := os.MkdirAll(spec.TempDir, 0o750); err != nil {
		return err
	}
	xmlBytes := BuildTaskXML(spec)
	xmlPath := filepath.Join(spec.TempDir, "aam_task.xml")
	if err := os.WriteFile(xmlPath, xmlBytes, 0o600); err != nil {
		return err
	}
	defer func() { _ = os.Remove(xmlPath) }()

	res := RunSystemTool(context.Background(), "schtasks", []string{"/Create", "/TN", spec.Name, "/XML", xmlPath, "/F"}, 30*time.Second)
	if res.SpawnErr != nil {
		return res.SpawnErr
	}
	if res.Exit != 0 {
		return fmt.Errorf("schtasks /Create exit %d: %s %s", res.Exit, strings.TrimSpace(res.Stderr), strings.TrimSpace(res.Stdout))
	}
	return nil
}

// DeleteTask removes a scheduled task (returns nil if not found).
func DeleteTask(name string) error {
	res := RunSystemTool(context.Background(), "schtasks", []string{"/Delete", "/TN", name, "/F"}, 30*time.Second)
	if res.SpawnErr != nil {
		return res.SpawnErr
	}
	if res.Exit != 0 {
		combined := strings.ToLower(res.Stdout + " " + res.Stderr)
		if strings.Contains(combined, "cannot find") || strings.Contains(combined, "does not exist") {
			return nil
		}
		return fmt.Errorf("schtasks /Delete exit %d: %s", res.Exit, strings.TrimSpace(res.Stderr))
	}
	return nil
}

// QueryTask queries an existing scheduled task via schtasks /Query /XML.
func QueryTask(name string) (TaskInfo, error) {
	res := RunSystemTool(context.Background(), "schtasks", []string{"/Query", "/TN", name, "/XML"}, 30*time.Second)
	if res.SpawnErr != nil {
		return TaskInfo{}, res.SpawnErr
	}
	if res.Exit != 0 {
		return TaskInfo{Exists: false}, nil
	}
	return ParseTaskXML([]byte(res.Stdout))
}

// QueryFirewall checks whether ruleName exists in Windows Firewall.
func QueryFirewall(ruleName string) (FirewallRuleInfo, error) {
	res := RunSystemTool(context.Background(), "netsh", []string{"advfirewall", "firewall", "show", "rule", "name=" + ruleName}, 15*time.Second)
	if res.SpawnErr != nil {
		return FirewallRuleInfo{}, res.SpawnErr
	}
	if res.Exit != 0 {
		return FirewallRuleInfo{Exists: false}, nil
	}
	return FirewallRuleInfo{Exists: true, Enabled: strings.Contains(res.Stdout, "Enabled:                              Yes")}, nil
}
