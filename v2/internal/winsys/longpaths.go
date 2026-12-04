package winsys

// Windows long paths (P245). The installer sets this value to 1 when it is not already 1; doctor reads it. The
// product and rclone handle long paths without it (experiments/2026-12-04_long_paths.md); it is a safety net.
const (
	// LongPathsKey is the registry key (relative to HKEY_LOCAL_MACHINE) of the long-path setting.
	LongPathsKey = `SYSTEM\CurrentControlSet\Control\FileSystem`
	// LongPathsValue is the DWORD value name; 1 means long paths are enabled.
	LongPathsValue = "LongPathsEnabled"
)
