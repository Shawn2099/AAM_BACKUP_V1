package winsys

// Read-only domain controller storage paths (P168, P171): where the Active Directory database, its logs and
// SYSVOL live. The backup source must never contain them. Registry reads are in adpaths_windows.go.

// Registry locations (relative to HKEY_LOCAL_MACHINE) of the domain controller paths.
const (
	ntdsParametersKey     = `SYSTEM\CurrentControlSet\Services\NTDS\Parameters`
	netlogonParametersKey = `SYSTEM\CurrentControlSet\Services\Netlogon\Parameters`
)

// ADPaths holds the domain controller paths as the registry gives them. An empty field was not set (the
// machine is not a domain controller, or the value is absent).
type ADPaths struct {
	DatabaseFile string // NTDS "DSA Database file", e.g. C:\Windows\NTDS\ntds.dit
	LogFilesDir  string // NTDS "Database log files path", e.g. C:\Windows\NTDS
	SysVol       string // Netlogon "SysVol", e.g. C:\Windows\SYSVOL\sysvol
}

// NamedPath is a path with a label for messages.
type NamedPath struct {
	Label string
	Path  string
}

// Named lists the set paths with a plain-language label each.
func (p ADPaths) Named() []NamedPath {
	var out []NamedPath
	add := func(label, path string) {
		if path != "" {
			out = append(out, NamedPath{Label: label, Path: path})
		}
	}
	add("the Active Directory database", p.DatabaseFile)
	add("the Active Directory log files", p.LogFilesDir)
	add("SYSVOL", p.SysVol)
	return out
}
