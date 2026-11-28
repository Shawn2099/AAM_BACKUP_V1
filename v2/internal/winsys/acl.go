package winsys

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	sidSystem         = "*S-1-5-18"
	sidAdministrators = "*S-1-5-32-544"
	sidUsers          = "*S-1-5-32-545"
	sidAuthenticated  = "*S-1-5-11"
	sidEveryone       = "*S-1-1-0"
)

func formatSIDGrant(sid string) string {
	if strings.HasPrefix(sid, "*") {
		return sid
	}
	return "*" + sid
}

// ACLRootArgv builds icacls commands for Root: grant FIRST, then inheritance off, then remove broad groups.
func ACLRootArgv(root, serviceSID string) [][]string {
	svc := formatSIDGrant(serviceSID)
	return [][]string{
		{root, "/grant", sidSystem + ":(OI)(CI)F", sidAdministrators + ":(OI)(CI)F", svc + ":(OI)(CI)F"},
		{root, "/inheritance:r"},
		{root, "/remove:g", sidUsers, sidAuthenticated, sidEveryone},
	}
}

// ACLRootRepairArgv builds recursive icacls commands for Root repair.
func ACLRootRepairArgv(root, serviceSID string) [][]string {
	svc := formatSIDGrant(serviceSID)
	return [][]string{
		{root, "/grant", sidSystem + ":(OI)(CI)F", sidAdministrators + ":(OI)(CI)F", svc + ":(OI)(CI)F", "/T", "/C"},
		{root, "/inheritance:r", "/T", "/C"},
		{root, "/remove:g", sidUsers, sidAuthenticated, sidEveryone, "/T", "/C"},
	}
}

// ACLSourceParentArgv builds an icacls grant for source parent folder creation.
func ACLSourceParentArgv(parent, serviceSID string) []string {
	svc := formatSIDGrant(serviceSID)
	return []string{parent, "/grant", svc + ":(CI)AD"}
}

// ACLKeyArgv builds icacls commands for TLS private key read access.
func ACLKeyArgv(path, serviceSID string) [][]string {
	svc := formatSIDGrant(serviceSID)
	return [][]string{
		{path, "/grant", sidSystem + ":F", sidAdministrators + ":F", svc + ":R"},
		{path, "/inheritance:r"},
		{path, "/remove:g", sidUsers, sidAuthenticated, sidEveryone},
	}
}

// ACLPrivateDirArgv builds icacls commands for a user-private directory.
func ACLPrivateDirArgv(dir, userSID string) [][]string {
	u := formatSIDGrant(userSID)
	return [][]string{
		{dir, "/grant", sidSystem + ":(OI)(CI)F", sidAdministrators + ":(OI)(CI)F", u + ":(OI)(CI)F"},
		{dir, "/inheritance:r"},
		{dir, "/remove:g", sidUsers, sidAuthenticated, sidEveryone},
	}
}

// ApplyACL executes each icacls argv via RunSystemTool.
func ApplyACL(ctx context.Context, argvs [][]string) error {
	for _, argv := range argvs {
		res := RunSystemTool(ctx, "icacls", argv, 30*time.Second)
		if res.SpawnErr != nil {
			return fmt.Errorf("icacls spawn: %w", res.SpawnErr)
		}
		if res.Exit != 0 {
			first := strings.SplitN(strings.TrimSpace(res.Stderr), "\n", 2)[0]
			if first == "" {
				first = strings.SplitN(strings.TrimSpace(res.Stdout), "\n", 2)[0]
			}
			return fmt.Errorf("icacls exit %d: %s", res.Exit, first)
		}
	}
	return nil
}

// FirewallAddArgv builds netsh advfirewall add rule argv.
func FirewallAddArgv(ruleName string, port int) []string {
	return []string{
		"advfirewall", "firewall", "add", "rule",
		"name=" + ruleName,
		"dir=in",
		"action=allow",
		"protocol=TCP",
		fmt.Sprintf("localport=%d", port),
		"remoteip=localsubnet",
	}
}

// FirewallDeleteArgv builds netsh advfirewall delete rule argv.
func FirewallDeleteArgv(ruleName string) []string {
	return []string{
		"advfirewall", "firewall", "delete", "rule",
		"name=" + ruleName,
	}
}
