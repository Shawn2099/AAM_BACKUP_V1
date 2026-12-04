package rclone

import (
	"fmt"
	"path/filepath"
)

// BuildCheckList is the check of an explicit list of files (the quick check after a sync, and the second check
// after a repair): `check src remote --one-way --files-from-raw <list> --combined <diff>`, hashing each listed
// file. rclone refuses --files-from-raw together with any filter, so there is no tree filter: the list is
// explicit. step names the log (<step>.rclone.jsonl).
//
// --no-traverse makes rclone look up each listed file by itself instead of listing its folder (A1): in a
// snapshot, the folder entry of a file a program held open and grew in place keeps the old size (NTFS refreshes
// it only when the file is next opened, which a read-only snapshot cannot do), while the file itself, which the
// copy read, has the new one. A folder listing then reports "sizes differ" for a copy that is right. The lookup
// gives the size the copy saw, and the hash comparison that follows is unchanged, so a wrong copy still fails.
// The list holds only the files copied in this pass, so one lookup per file stays cheap.
func BuildCheckList(k Kind, src, remote, runDir, listFile, step, diffFile string) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if src == "" || remote == "" || listFile == "" || diffFile == "" || step == "" {
		return nil, fmt.Errorf("%w: empty src, remote, list, diff or step", ErrBadArgs)
	}
	args := []string{"check", src, remote, "--one-way", "--files-from-raw", listFile, "--no-traverse", "--combined", diffFile}
	args = appendLog(args, runDir, step)
	args = appendStats(args)
	args = appendNetTransfer(args)
	args = appendTreeNoFilter(args)
	args = appendTargetX(args, k)
	return args, nil
}

// BuildFullCheck is the full check of one year (ARCHITECTURE s12, P118): `check src remote --combined <diff>`,
// both ways, with the tree filter of the sync, reading the same snapshot as that night's backup. The log is
// full_check.rclone.jsonl.
func BuildFullCheck(k Kind, src, remote, runDir, diffFile string, t TreeOpts) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if src == "" || remote == "" || diffFile == "" {
		return nil, fmt.Errorf("%w: empty src, remote or diff", ErrBadArgs)
	}
	args := []string{"check", src, remote, "--combined", diffFile}
	args = appendLog(args, runDir, "full_check")
	args = appendStats(args)
	args = appendNetTransfer(args)
	args = appendTree(args, t)
	args = appendTargetX(args, k)
	return args, nil
}

// BuildRepair is the self-repair copy (ARCHITECTURE s12, P99): `copy src remote --files-from-raw <list>
// --ignore-times`, so a file with the same size and time is copied again (SC-07). It never deletes. On the NAS
// backupDir is required: the bad copy goes to `_versions`. The log is repair.rclone.jsonl.
func BuildRepair(k Kind, src, remote, runDir, listFile, backupDir string) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if src == "" || remote == "" || listFile == "" {
		return nil, fmt.Errorf("%w: empty src, remote or list", ErrBadArgs)
	}
	if k == KindSMB && backupDir == "" {
		return nil, fmt.Errorf("%w: smb repair requires BackupDir", ErrBadArgs)
	}
	if k == KindGCS && backupDir != "" {
		return nil, fmt.Errorf("%w: gcs must not set BackupDir", ErrBadArgs)
	}
	args := []string{"copy", src, remote, "--files-from-raw", listFile, "--ignore-times"}
	if k == KindGCS {
		args = append(args, "--gcs-no-check-bucket", "--gcs-storage-class", "STANDARD")
	} else {
		args = append(args, "--backup-dir", backupDir, "--partial-suffix", PartialSuffix)
	}
	args = appendLog(args, runDir, "repair")
	args = appendStats(args)
	args = appendNetTransfer(args)
	args = appendTreeNoFilter(args)
	args = appendTargetX(args, k)
	return args, nil
}

// RunFile returns <runDir>\<name>.
func RunFile(runDir, name string) string { return filepath.Join(runDir, name) }
