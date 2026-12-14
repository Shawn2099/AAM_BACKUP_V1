package winsys

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	sidSystem         = "*S-1-5-18"
	sidSystemString   = "S-1-5-18" // sidSystem without the icacls "*" prefix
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

// The service runs as Local System (P52), so every service ACL grants SYSTEM and Administrators only.

// ACLRootArgv builds icacls commands for Root: grant FIRST, then inheritance off, then remove broad groups.
func ACLRootArgv(root string) [][]string {
	return [][]string{
		{root, "/grant", sidSystem + ":(OI)(CI)F", sidAdministrators + ":(OI)(CI)F"},
		{root, "/inheritance:r"},
		{root, "/remove:g", sidUsers, sidAuthenticated, sidEveryone},
	}
}

// ACLRootOwnerArgv builds the icacls command that makes Administrators the owner of Root and everything in it
// (#55). An owner can change the ACL, so a folder pre-created by another account must not keep that owner.
func ACLRootOwnerArgv(root string) []string {
	return []string{root, "/setowner", sidAdministrators, "/T", "/C"}
}

// ACLRootRepairArgv builds recursive icacls commands for Root repair.
func ACLRootRepairArgv(root string) [][]string {
	return [][]string{
		{root, "/grant", sidSystem + ":(OI)(CI)F", sidAdministrators + ":(OI)(CI)F", "/T", "/C"},
		{root, "/inheritance:r", "/T", "/C"},
		{root, "/remove:g", sidUsers, sidAuthenticated, sidEveryone, "/T", "/C"},
	}
}

// ACLSourceParentArgv builds an icacls grant that lets SYSTEM create the FY folders in the source's parent
// folder. (AD) has no inheritance flag, so it applies to that one folder and is not inherited by its
// subfolders (STATUS I6).
func ACLSourceParentArgv(parent string) []string {
	return []string{parent, "/grant", sidSystem + ":(AD)"}
}

// ACLKeyArgv builds icacls commands for the TLS private key: SYSTEM and Administrators only.
func ACLKeyArgv(path string) [][]string {
	return [][]string{
		{path, "/grant", sidSystem + ":F", sidAdministrators + ":F"},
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
	return ApplyACLLimit(ctx, argvs, 30*time.Second)
}

// ApplyACLLimit is ApplyACL with a time limit for each icacls call. A call that does not end in time is an
// error that says so (before, it was an exit code with no text).
func ApplyACLLimit(ctx context.Context, argvs [][]string, limit time.Duration) error {
	for _, argv := range argvs {
		res := RunSystemTool(ctx, "icacls", argv, limit)
		if res.SpawnErr != nil {
			return fmt.Errorf("icacls spawn: %w", res.SpawnErr)
		}
		if res.TimedOut {
			return fmt.Errorf("icacls %s did not finish in %s", argv[0], limit)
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

// ACE is one access control entry of a DACL, as SystemCanCreateFolders reads it.
type ACE struct {
	Allow bool   // true for an access-allowed ACE, false for an access-denied ACE
	Flags uint8  // ACE_HEADER flags
	Mask  uint32 // access mask
	SID   string // string SID of the trustee
}

const (
	aceInheritOnly     = 0x08       // INHERIT_ONLY_ACE: applies to children only, not to this folder
	rightAddSubdir     = 0x00000004 // FILE_ADD_SUBDIRECTORY
	rightGenericAll    = 0x10000000
	rightGenericWrite  = 0x40000000
	createFolderRights = rightAddSubdir | rightGenericAll | rightGenericWrite
)

// SystemMayCreateFolders reports whether a DACL already lets Local System (the service) create subfolders
// in the folder itself: an allow ACE for SYSTEM with FILE_ADD_SUBDIRECTORY (or generic all/write) that is not
// inherit-only, and no deny ACE for SYSTEM on those rights. Pure, so it is table-tested on every OS.
func SystemMayCreateFolders(aces []ACE) bool {
	allowed := false
	for _, a := range aces {
		if a.SID != sidSystemString || a.Flags&aceInheritOnly != 0 || a.Mask&createFolderRights == 0 {
			continue
		}
		if !a.Allow {
			return false
		}
		allowed = true
	}
	return allowed
}
