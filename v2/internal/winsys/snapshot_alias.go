package winsys

import (
	"errors"
	"fmt"
	"strings"
)

// Snapshot names (pipeline_real_vss_trialbox experiment, case 6c): rclone 1.76.0 cannot list the root of a
// snapshot device path (\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopyN\ gives "directory not found" in
// every spelling), while it lists \\?\<name>\ when <name> is a DOS device name whose target is the snapshot
// device. So each snapshot this program makes gets one drive-less DOS device name, AAMSNAP_<GUID>, derived
// from its recorded ID, and every reader (rclone and Go) reads \\?\AAMSNAP_<GUID>\<folder>. The name is an
// object-manager entry only: no file system object is made, and removing it can never delete files.
// LocalSystem (the service) defines it in the global namespace; it lasts until it is removed or the machine
// restarts.

// DefineDosDevice flags (winbase.h).
const (
	dddRawTargetPath       = 0x1
	dddRemoveDefinition    = 0x2
	dddExactMatchOnRemove  = 0x4
	dddNoBroadcastSystem   = 0x8
	snapAliasPrefix        = "AAMSNAP_"
	globalRootPrefix       = `\\?\GLOBALROOT`
	maxAliasRemovals       = 8 // a name defined more than once is a stack of definitions
	errorFileNotFoundErrno = 2 // ERROR_FILE_NOT_FOUND: the name (with that target) is not defined
)

// ErrSnapAlias: the snapshot's DOS device name could not be defined or removed.
var ErrSnapAlias = errors.New("winsys: snapshot name failed")

// errDosDeviceNotFound is what a dosDevice call returns for ERROR_FILE_NOT_FOUND.
var errDosDeviceNotFound = errors.New("dos device name not defined")

// SnapshotAliasName is the DOS device name of the snapshot with this ID: AAMSNAP_<GUID>, upper case.
func SnapshotAliasName(id string) (string, error) {
	nid, err := NormalizeShadowID(id)
	if err != nil {
		return "", err
	}
	return snapAliasPrefix + strings.Trim(nid, "{}"), nil
}

// SnapshotAliasRoot is the root folder of the snapshot read through its name: \\?\AAMSNAP_<GUID>\ (the
// trailing backslash is part of it).
func SnapshotAliasRoot(id string) (string, error) {
	n, err := SnapshotAliasName(id)
	if err != nil {
		return "", err
	}
	return `\\?\` + n + `\`, nil
}

// aliasTarget turns \\?\GLOBALROOT\Device\X into the raw target \Device\X.
func aliasTarget(devicePath string) (string, error) {
	if !reDevicePath.MatchString(devicePath) {
		return "", fmt.Errorf("%w: unexpected device path %q", ErrSnapAlias, devicePath)
	}
	return devicePath[len(globalRootPrefix):], nil
}

// SnapshotPathUnder is SnapshotPath with the snapshot read through root (from AliasSnapshot) instead of
// the device path: root for the volume root, root + the folder below the mount point otherwise.
func SnapshotPathUnder(snap Snapshot, root, volumeMount, sourcePath string) (string, error) {
	dev, err := SnapshotPath(snap, volumeMount, sourcePath)
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(root, `\`) {
		return "", fmt.Errorf("winsys: snapshot path: root %q has no trailing backslash", root)
	}
	return root + strings.TrimPrefix(dev, snap.DevicePath+`\`), nil
}

// AliasSnapshot defines the snapshot's DOS device name (raw target \Device\HarddiskVolumeShadowCopyN) and
// returns the root to read, \\?\AAMSNAP_<GUID>\.
func (v VSS) AliasSnapshot(snap Snapshot) (string, error) {
	name, err := SnapshotAliasName(snap.ID)
	if err != nil {
		return "", err
	}
	target, err := aliasTarget(snap.DevicePath)
	if err != nil {
		return "", err
	}
	if err := v.dos()(dddRawTargetPath|dddNoBroadcastSystem, name, target); err != nil {
		return "", fmt.Errorf("%w: define %s -> %s: %v", ErrSnapAlias, name, target, err)
	}
	return `\\?\` + name + `\`, nil
}

// UnaliasSnapshot removes the snapshot's DOS device name, and only a definition whose target is exactly
// this snapshot's device (a name pointing anywhere else is left alone). A name that is not defined (never
// made, already removed, or gone with a restart) is success. An empty device path means no name was ever
// made (the snapshot's device was never read): nothing to do.
func (v VSS) UnaliasSnapshot(id, devicePath string) error {
	if devicePath == "" {
		return nil
	}
	name, err := SnapshotAliasName(id)
	if err != nil {
		return err
	}
	target, err := aliasTarget(devicePath)
	if err != nil {
		return err
	}
	for i := 0; i < maxAliasRemovals; i++ {
		err := v.dos()(dddRawTargetPath|dddRemoveDefinition|dddExactMatchOnRemove|dddNoBroadcastSystem, name, target)
		if errors.Is(err, errDosDeviceNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: remove %s: %v", ErrSnapAlias, name, err)
		}
	}
	return fmt.Errorf("%w: %s still defined after %d removals", ErrSnapAlias, name, maxAliasRemovals)
}

func (v VSS) dos() func(flags uint32, name, target string) error {
	if v.DosDevice != nil {
		return v.DosDevice
	}
	return defineDosDevice
}
