//go:build windows

package winsys

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// VolumeOf finds the volume holding path (ARCHITECTURE s5 [d6]). Junctions and symbolic links are resolved
// first (B4), then GetVolumePathName gives the mount point and GetVolumeInformation the serial number and
// file system. A network path, a drive type other than fixed, or a file system other than NTFS/ReFS is
// returned in VolumeInfo.CannotSnapshot with a nil error: the caller runs from the drive. A path that does
// not exist or cannot be opened is an error.
func VolumeOf(path string) (VolumeInfo, error) {
	info := VolumeInfo{SourcePath: path}
	if isNetworkPath(path) {
		info.RealPath = path
		info.DriveType = "remote"
		info.CannotSnapshot = CannotSnapshotNetwork
		return info, nil
	}
	real, err := ResolveFinalPath(path)
	if err != nil {
		return info, fmt.Errorf("winsys: volume of %s: resolve: %w", path, err)
	}
	info.RealPath = real
	if isNetworkPath(real) {
		info.DriveType = "remote"
		info.CannotSnapshot = CannotSnapshotNetwork
		return info, nil
	}

	p, err := windows.UTF16PtrFromString(real)
	if err != nil {
		return info, err
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	if err := windows.GetVolumePathName(p, &buf[0], uint32(len(buf))); err != nil {
		return info, fmt.Errorf("winsys: volume of %s: GetVolumePathName: %w", real, err)
	}
	info.Mount = windows.UTF16ToString(buf)
	mp, err := windows.UTF16PtrFromString(info.Mount)
	if err != nil {
		return info, err
	}

	info.DriveType = driveTypeName(windows.GetDriveType(mp))
	if info.DriveType == "remote" {
		info.CannotSnapshot = CannotSnapshotNetwork
		return info, nil
	}

	guid := make([]uint16, 64)
	if err := windows.GetVolumeNameForVolumeMountPoint(mp, &guid[0], uint32(len(guid))); err != nil {
		return info, fmt.Errorf("winsys: volume of %s: volume name of %s: %w", real, info.Mount, err)
	}
	info.GUIDPath = windows.UTF16ToString(guid)

	var serial, maxComp, flags uint32
	fsName := make([]uint16, windows.MAX_PATH+1)
	if err := windows.GetVolumeInformation(mp, nil, 0, &serial, &maxComp, &flags, &fsName[0], uint32(len(fsName))); err != nil {
		return info, fmt.Errorf("winsys: volume of %s: GetVolumeInformation(%s): %w", real, info.Mount, err)
	}
	info.Serial = serial
	info.FileSystem = windows.UTF16ToString(fsName)
	info.CannotSnapshot = cannotSnapshotReason(info.DriveType, info.FileSystem)
	return info, nil
}

func driveTypeName(t uint32) string {
	switch t {
	case windows.DRIVE_FIXED:
		return "fixed"
	case windows.DRIVE_REMOVABLE:
		return "removable"
	case windows.DRIVE_REMOTE:
		return "remote"
	case windows.DRIVE_CDROM:
		return "cdrom"
	case windows.DRIVE_RAMDISK:
		return "ramdisk"
	case windows.DRIVE_NO_ROOT_DIR:
		return "no_root_dir"
	}
	return "unknown"
}
