package doctor

// Host checks for a production server (P166, P168, P171, P175): the time source, the shadow storage of the
// source drive, and the domain controller database paths. All three only read. Nothing here changes the time,
// the shadow storage or any service; each result tells a person what to do.

import (
	"context"
	"fmt"
	"strings"

	"aam/internal/winsys"
)

// HostProbe is the winsys subset the host rows read. A nil HostProbe leaves the rows SKIPPED.
type HostProbe interface {
	IsDomainController(ctx context.Context) (bool, error)
	TimeServiceStatus(ctx context.Context) (winsys.TimeServiceStatus, error)
	VolumeOf(path string) (winsys.VolumeInfo, error)
	ShadowStorage(ctx context.Context, volume string) ([]winsys.ShadowStorageInfo, error)
	DiskSpace(path string) (total, free int64, err error)
	ADPaths() (winsys.ADPaths, error)
	LongPathsEnabled() (bool, error)
}

// Shadow storage thresholds (P175): a warning when the storage shares the source drive and that drive is
// nearly full.
const (
	shadowMinFreePercent = 20
	shadowMinFreeBytes   = int64(50) << 30
)

func hostRows() []checkRow {
	return []checkRow{
		{id: "time_source", fullOnly: true, fn: checkTimeSource},
		{id: "shadow_storage", elevated: true, needsCfg: true, fullOnly: true, fn: checkShadowStorage},
		{id: "dc_paths", needsCfg: true, fullOnly: true, fn: checkDCPaths},
		{id: "long_paths", fullOnly: true, fn: checkLongPaths},
	}
}

// ---- long_paths (P245) ----

// checkLongPaths reports the Windows long-path setting. Off is a WARNING only: the product and rclone handle
// long paths without it (experiments/2026-12-04_long_paths.md); install sets it.
func checkLongPaths(_ context.Context, rs *runState) Check {
	h := rs.d.Host
	if h == nil {
		return skipf("the main server check is not connected")
	}
	on, err := h.LongPathsEnabled()
	if err != nil {
		return warnf("AAM Backup could not read the Windows long-path setting")
	}
	if !on {
		return warnf("Windows long paths are off (LongPathsEnabled). To turn them on, run aam install again as administrator.")
	}
	return passf("Windows long paths are on")
}

// ---- time_source ----

func checkTimeSource(ctx context.Context, rs *runState) Check {
	h := rs.d.Host
	if h == nil {
		return skipf("the main server check is not connected")
	}
	isDC, dcErr := h.IsDomainController(ctx)
	st, stErr := h.TimeServiceStatus(ctx)
	return timeSourceVerdict(isDC, dcErr, st, stErr)
}

// timeSourceVerdict decides the time_source row. A domain controller is never changed (P171); a machine whose
// role could not be read is treated as one for the advice, and an unreadable status is never OK.
func timeSourceVerdict(isDC bool, dcErr error, st winsys.TimeServiceStatus, stErr error) Check {
	if stErr != nil {
		return warnf("AAM Backup could not read the Windows time status. Make sure that the Windows Time service runs.")
	}
	roleKnown := dcErr == nil
	if (st.LeapKnown && st.Leap == 3) || st.LocalSource() {
		switch {
		case !roleKnown:
			return warnf("The clock does not use an external time source. Ask an administrator to check it.")
		case isDC:
			return warnf("The time server of the domain has no internet time source. Ask an administrator to set one.")
		}
		return warnf("The clock of the main server does not use a time source. Ask an administrator to check the Windows Time service.")
	}
	synced, known := st.Synchronised()
	if !known {
		return warnf("AAM Backup could not read all of the time source status. Ask an administrator to check the Windows Time service.")
	}
	if !synced {
		return warnf("The clock of the main server does not use a time source. Ask an administrator to check the Windows Time service.")
	}
	return passf("time source: %s", st.Source)
}

// ---- shadow_storage ----

func checkShadowStorage(ctx context.Context, rs *runState) Check {
	h := rs.d.Host
	if h == nil {
		return skipf("the main server check is not connected")
	}
	cfg, _ := rs.configUsable()
	vol, err := h.VolumeOf(cfg.Source.Path)
	if err != nil {
		return warnf("AAM Backup could not read the drive of the source folder, so it did not check shadow storage")
	}
	if vol.CannotSnapshot != "" {
		return Check{State: Info, Message: "source is not on a local NTFS drive: no snapshot, no shadow storage needed"}
	}
	assoc, err := h.ShadowStorage(ctx, vol.GUIDPath)
	if err != nil {
		return warnf("AAM Backup could not read the shadow storage settings of %s. Run aam doctor as administrator.", driveLabel(vol.Mount))
	}
	return shadowVerdict(vol, assoc, h.DiskSpace)
}

// shadowVerdict decides the shadow_storage row from the source volume, its storage associations and a space
// reader for a volume path.
func shadowVerdict(vol winsys.VolumeInfo, assoc []winsys.ShadowStorageInfo, space func(string) (int64, int64, error)) Check {
	src := driveLabel(vol.Mount)
	storeLabel, storeRoot, limit := src, vol.Mount, "no storage set yet, Windows will use the source drive"
	onSource := true
	for _, a := range assoc {
		if !strings.EqualFold(strings.TrimSuffix(a.Volume, `\`), strings.TrimSuffix(vol.GUIDPath, `\`)) {
			continue
		}
		storeRoot = a.DiffVolumeName
		if storeRoot == "" {
			storeRoot = a.DiffVolume
		}
		storeLabel = driveLabel(a.DiffVolumeName)
		if a.DiffVolumeName == "" {
			storeLabel = "another drive"
		}
		onSource = strings.EqualFold(strings.TrimSuffix(a.DiffVolume, `\`), strings.TrimSuffix(vol.GUIDPath, `\`))
		limit = "no size limit"
		if !a.MaxUnbounded {
			limit = "limit " + humanBytes(a.Max)
		}
		break
	}
	total, free, err := space(storeRoot)
	if err != nil || total <= 0 {
		return warnf("AAM Backup could not read the free space of the drive with the shadow storage of %s", src)
	}
	pct := free * 100 / total
	detail := fmt.Sprintf("shadow storage of %s is on %s (%s), %s free (%d%%)", src, storeLabel, limit, humanBytes(uint64(free)), pct)
	if onSource && (pct < shadowMinFreePercent || free < shadowMinFreeBytes) {
		return warnf("Shadow storage of %s is on %s with %s free (%d%%). Ask an administrator to move it to a different drive and set a size limit.",
			src, src, humanBytes(uint64(free)), pct)
	}
	return passf("%s", detail)
}

// ---- dc_paths ----

func checkDCPaths(ctx context.Context, rs *runState) Check {
	h := rs.d.Host
	if h == nil {
		return skipf("the main server check is not connected")
	}
	cfg, _ := rs.configUsable()
	isDC, err := h.IsDomainController(ctx)
	if err != nil {
		return warnf("AAM Backup could not read if this is a domain controller, so it did not check the domain database paths")
	}
	if !isDC {
		return passf("this is not a domain controller")
	}
	p, err := h.ADPaths()
	if err != nil {
		return warnf("AAM Backup could not read the domain controller database paths")
	}
	return adPathsVerdict(cfg.Source.Path, p)
}

// adPathsVerdict fails when the Active Directory database, its logs or SYSVOL are inside the backup source
// folder, or the source is inside one of them. No paths set on a domain controller is a WARNING.
func adPathsVerdict(source string, p winsys.ADPaths) Check {
	named := p.Named()
	if len(named) == 0 {
		return warnf("AAM Backup did not find the domain controller database paths. Check them manually.")
	}
	for _, n := range named {
		if pathWithin(n.Path, source) {
			return failf("%s (%s) is in the backup source folder. Choose a source that does not contain it.", n.Label, n.Path)
		}
		if pathWithin(source, n.Path) {
			return failf("The backup source folder is in %s (%s). Choose a different source.", n.Label, n.Path)
		}
	}
	return passf("the domain database and SYSVOL are not in the source folder")
}

// pathWithin reports whether child is parent or below it. Windows paths compare without case; a path that is
// not absolute never matches.
func pathWithin(child, parent string) bool {
	c, p := normWinPath(child), normWinPath(parent)
	if c == "" || p == "" {
		return false
	}
	return c == p || strings.HasPrefix(c, p+`\`)
}

func normWinPath(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[1] != ':' {
		return ""
	}
	s = strings.ReplaceAll(s, "/", `\`)

	return strings.ToLower(strings.TrimRight(s, `\`))
}

func driveLabel(mount string) string {
	if mount == "" {
		return "the source drive"
	}
	return strings.TrimSuffix(mount, `\`)
}

func humanBytes(n uint64) string {
	const gb = 1 << 30
	switch {
	case n >= gb:
		return fmt.Sprintf("%d GB", n/gb)
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d KB", n>>10)
}
