package winsys

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
)

// Source snapshots (ARCHITECTURE s5): Windows VSS through the WMI class Win32_ShadowCopy, context
// ClientAccessible, called with Windows PowerShell 5.1 CIM cmdlets (P69). This file holds everything that
// does not need Windows: types, typed errors, the fixed scripts, strict parsing of their output and the
// snapshot path rule. The calls into Windows are in snapshot_windows.go / volume_windows.go.

// Snapshots is the VSS surface used by the snapshot manager (core/snap). VSS is the real one; FakeSnapshots
// is the scripted stand-in for tests.
type Snapshots interface {
	// VolumeOf finds the volume holding path (junctions and links resolved first). A volume that cannot be
	// snapshotted is reported in VolumeInfo.CannotSnapshot, not as an error.
	VolumeOf(path string) (VolumeInfo, error)
	// CreateSnapshot makes one persistent ClientAccessible snapshot of volume (a volume GUID path such as
	// \\?\Volume{...}\ or a mount point such as E:\). When the snapshot was made but its device path could
	// not be read, the returned Snapshot carries the ID together with an ErrSnapNoDevice error: the caller
	// must still record (and delete) that ID.
	CreateSnapshot(ctx context.Context, volume string) (Snapshot, error)
	// SnapshotExists reports whether the snapshot with this ID is listed by Windows. An error is never
	// turned into false.
	SnapshotExists(ctx context.Context, id string) (bool, error)
	// ListSnapshots lists every snapshot on the machine, ours or not.
	ListSnapshots(ctx context.Context) ([]SnapshotInfo, error)
	// DeleteSnapshot deletes one snapshot by ID; an ID that is not listed is success.
	DeleteSnapshot(ctx context.Context, id string) error
	// ShadowStorage reports the shadow storage associations for volume (all when volume is empty). It
	// changes nothing (P105).
	ShadowStorage(ctx context.Context, volume string) ([]ShadowStorageInfo, error)
	// AliasSnapshot gives a snapshot this program made its drive-less DOS device name and returns the
	// root to read through it (\\?\AAMSNAP_<GUID>\, see snapshot_alias.go): rclone cannot list the root
	// of the device path itself.
	AliasSnapshot(snap Snapshot) (string, error)
	// UnaliasSnapshot removes that name (only while it points at devicePath); not defined is success.
	UnaliasSnapshot(id, devicePath string) error
}

// CannotSnapshotReason says why a source runs from the drive without trying a snapshot. Empty means a
// snapshot can be tried.
type CannotSnapshotReason string

const (
	// CannotSnapshotNetwork: the source is on a network path or a mapped network drive.
	CannotSnapshotNetwork CannotSnapshotReason = "network_path"
	// CannotSnapshotFileSystem: the volume's file system is not NTFS or ReFS.
	CannotSnapshotFileSystem CannotSnapshotReason = "file_system"
	// CannotSnapshotDriveType: removable, CD/DVD, RAM disk or unknown drive type.
	CannotSnapshotDriveType CannotSnapshotReason = "drive_type"
)

// VolumeInfo describes the volume holding a source path.
type VolumeInfo struct {
	SourcePath string // as given
	RealPath   string // junctions, links and 8.3 names resolved
	Mount      string // volume mount point with trailing backslash, e.g. E:\ or C:\mnt\data\
	GUIDPath   string // \\?\Volume{...}\
	Serial     uint32 // volume serial number (P119, P147)
	FileSystem string // NTFS, ReFS, FAT32, ...
	DriveType  string // fixed, removable, remote, cdrom, ramdisk, unknown, no_root_dir
	// CannotSnapshot is set when no snapshot is tried; the caller runs from the drive.
	CannotSnapshot CannotSnapshotReason
}

// SerialText formats the serial the way Windows shows it (dir, vol): XXXX-XXXX.
func (v VolumeInfo) SerialText() string { return FormatSerial(v.Serial) }

// FormatSerial formats a volume serial number as XXXX-XXXX (upper-case hex).
func FormatSerial(s uint32) string { return fmt.Sprintf("%04X-%04X", s>>16, s&0xFFFF) }

// Snapshot is one snapshot this program made.
type Snapshot struct {
	ID         string    // {GUID}, upper case
	DevicePath string    // \\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN
	Volume     string    // volume GUID path as Windows reports it
	CreatedAt  time.Time // InstallDate, UTC
}

// SnapshotInfo is one snapshot listed by Windows (anyone's).
type SnapshotInfo struct {
	ID         string
	Volume     string
	DevicePath string
	CreatedAt  time.Time
}

// ShadowStorageInfo is one shadow storage association (for setup and doctor reports only).
type ShadowStorageInfo struct {
	Volume         string // volume GUID path of the snapshotted volume
	VolumeName     string // its mount point, e.g. E:\ ("" if none)
	DiffVolume     string // volume GUID path holding the storage
	DiffVolumeName string // its mount point, e.g. C:\
	Used           uint64
	Allocated      uint64
	Max            uint64
	MaxUnbounded   bool // Max is "UNBOUNDED" (uint64 max)
}

// Typed snapshot errors. Each create failure is a *SnapError whose Kind is one of these (errors.Is works);
// a return value or exception not listed here is an *ErrSnapOther.
var (
	// ErrSnapNoSpace: Win32_ShadowCopy.Create returned 6, insufficient storage (B5).
	ErrSnapNoSpace = errors.New("winsys: snapshot: insufficient shadow storage space")
	// ErrSnapBusy: return value 9, another shadow copy operation is in progress (B5).
	ErrSnapBusy = errors.New("winsys: snapshot: another shadow copy operation is in progress")
	// ErrSnapUnavailable: VSS cannot be used at all: "Initialization failure" (service disabled, B5),
	// access denied (rv 1 or a CIM access error, LocalService in B1), or the class is missing.
	ErrSnapUnavailable = errors.New("winsys: snapshot: volume shadow copy service unavailable")
	// ErrSnapTimeout: the PowerShell call did not finish within its limit and was killed. For a create,
	// Windows may still finish making the snapshot afterwards; its ID is then unknown.
	ErrSnapTimeout = errors.New("winsys: snapshot: call timed out")
	// ErrSnapNoDevice: the snapshot was made (its ID is returned) but its device path could not be read.
	ErrSnapNoDevice = errors.New("winsys: snapshot: created but device path not read")
	// ErrSnapBadID: an ID that is not of the form {GUID}; nothing was started.
	ErrSnapBadID = errors.New("winsys: snapshot: invalid snapshot ID")
	// ErrSnapOutput: the PowerShell output could not be read (missing, repeated or malformed result line).
	ErrSnapOutput = errors.New("winsys: snapshot: unreadable tool output")
)

// SnapError is a classified snapshot failure.
type SnapError struct {
	Kind error  // one of the ErrSnap* sentinels
	RV   int    // Win32_ShadowCopy.Create return value, -1 when there was none
	Text string // exception text or tool output, for the log
}

func (e *SnapError) Error() string {
	if e.Text == "" {
		return fmt.Sprintf("%v (rv %d)", e.Kind, e.RV)
	}
	return fmt.Sprintf("%v (rv %d): %s", e.Kind, e.RV, e.Text)
}

func (e *SnapError) Unwrap() error { return e.Kind }

// ErrSnapOther is a create failure with a return value or exception not classified above.
type ErrSnapOther struct {
	RV   int
	Text string
}

func (e *ErrSnapOther) Error() string {
	return fmt.Sprintf("winsys: snapshot failed (rv %d %s): %s", e.RV, createRVText(e.RV), e.Text)
}

// createRVText names the documented Win32_ShadowCopy.Create return values.
func createRVText(rv int) string {
	switch rv {
	case 0:
		return "success"
	case 1:
		return "access denied"
	case 2:
		return "invalid argument"
	case 3:
		return "volume not found"
	case 4:
		return "volume not supported"
	case 5:
		return "unsupported shadow copy context"
	case 6:
		return "insufficient storage"
	case 7:
		return "volume in use"
	case 8:
		return "maximum number of shadow copies reached"
	case 9:
		return "another shadow copy operation in progress"
	case 10:
		return "provider vetoed the operation"
	case 11:
		return "provider not registered"
	case 12:
		return "provider failure"
	case 13:
		return "unknown error"
	case -1:
		return "no return value"
	}
	return "undocumented"
}

var (
	reShadowID   = regexp.MustCompile(`^\{[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}\}$`)
	reDevicePath = regexp.MustCompile(`^\\\\\?\\GLOBALROOT\\Device\\[A-Za-z0-9_]+$`)
	reVolumeGUID = regexp.MustCompile(`^\\\\\?\\Volume\{[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}\}\\$`)
	reDriveRoot  = regexp.MustCompile(`^[A-Za-z]:\\$`)
)

// NormalizeShadowID validates a snapshot ID ({GUID}) and returns it in upper case.
func NormalizeShadowID(id string) (string, error) {
	if !reShadowID.MatchString(id) {
		return "", fmt.Errorf("%w: %q", ErrSnapBadID, id)
	}
	return strings.ToUpper(id), nil
}

// validSnapVolume accepts the two volume forms passed to Create: a volume GUID path or a mount point
// (drive root or folder) ending with a backslash, with no control characters or quotes.
func validSnapVolume(v string) bool {
	if reVolumeGUID.MatchString(v) || reDriveRoot.MatchString(v) {
		return true
	}
	if len(v) < 4 || !reDriveRoot.MatchString(v[:3]) || !strings.HasSuffix(v, `\`) {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == '"' || r == 0x7f {
			return false
		}
	}
	return true
}

// SameVolume compares two volume GUID paths (or mount points) case-insensitively, ignoring a missing
// trailing backslash.
func SameVolume(a, b string) bool {
	return a != "" && strings.EqualFold(strings.TrimRight(a, `\`), strings.TrimRight(b, `\`))
}

// SnapshotPath returns the path that rclone and Go read for sourcePath inside the snapshot: the device
// path plus the source path below the volume mount point. A source that is the volume root gets the
// trailing backslash (the device path alone names the device, not its root folder). The result is never
// passed through filepath.Clean, which would drop that backslash.
func SnapshotPath(snap Snapshot, volumeMount, sourcePath string) (string, error) {
	if !reDevicePath.MatchString(snap.DevicePath) {
		return "", fmt.Errorf("winsys: snapshot path: unexpected device path %q", snap.DevicePath)
	}
	mount := strings.ReplaceAll(volumeMount, "/", `\`)
	if len(mount) < 3 || !reDriveRoot.MatchString(mount[:3]) {
		return "", fmt.Errorf("winsys: snapshot path: mount point %q is not a local drive path", volumeMount)
	}
	mount = collapseSeparators(mount)
	if !strings.HasSuffix(mount, `\`) {
		mount += `\`
	}
	src := strings.ReplaceAll(sourcePath, "/", `\`)
	if len(src) < 3 || !reDriveRoot.MatchString(src[:3]) {
		return "", fmt.Errorf("winsys: snapshot path: source %q is not an absolute local path", sourcePath)
	}
	src = collapseSeparators(src)
	for _, part := range strings.Split(src[3:], `\`) {
		if part == "." || part == ".." {
			return "", fmt.Errorf("winsys: snapshot path: source %q has a relative part", sourcePath)
		}
	}
	if !strings.HasSuffix(src, `\`) {
		src += `\`
	}
	if len(src) < len(mount) || !strings.EqualFold(src[:len(mount)], mount) {
		return "", fmt.Errorf("winsys: snapshot path: source %q is not on volume %q", sourcePath, volumeMount)
	}
	rel := strings.TrimSuffix(src[len(mount):], `\`)
	if rel == "" {
		return snap.DevicePath + `\`, nil
	}
	return snap.DevicePath + `\` + rel, nil
}

// collapseSeparators replaces runs of backslashes with one (paths here are drive paths, never UNC).
func collapseSeparators(p string) string {
	for strings.Contains(p, `\\`) {
		p = strings.ReplaceAll(p, `\\`, `\`)
	}
	return p
}

// isNetworkPath reports whether p is a UNC path (\\server\share or \\?\UNC\...).
func isNetworkPath(p string) bool {
	p = strings.ReplaceAll(p, "/", `\`)
	if strings.HasPrefix(strings.ToUpper(p), `\\?\UNC\`) {
		return true
	}
	return strings.HasPrefix(p, `\\`) && !strings.HasPrefix(p, `\\?\`) && !strings.HasPrefix(p, `\\.\`)
}

// cannotSnapshotReason decides from the drive type and file system whether a snapshot is tried.
func cannotSnapshotReason(driveType, fileSystem string) CannotSnapshotReason {
	switch driveType {
	case "remote":
		return CannotSnapshotNetwork
	case "fixed":
	default:
		return CannotSnapshotDriveType
	}
	if !strings.EqualFold(fileSystem, "NTFS") && !strings.EqualFold(fileSystem, "ReFS") {
		return CannotSnapshotFileSystem
	}
	return ""
}

// PowerShellArgs is the argument list for one fixed script: no profile, no prompts, policy Bypass, the
// script as -EncodedCommand (UTF-16LE, base64).
func PowerShellArgs(script string) []string {
	return []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encodePowerShell(script)}
}

func encodePowerShell(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return base64.StdEncoding.EncodeToString(b)
}
