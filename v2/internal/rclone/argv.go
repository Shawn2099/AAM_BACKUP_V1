// Package rclone builds canonical rclone argv, executes rclone safely, parses JSON logs, and classifies outcomes.
package rclone

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"aam/internal/core/target"
)

// Kind identifies the rclone backend kind.
type Kind string

const (
	KindGCS Kind = "gcs"
	KindSMB Kind = "smb"
)

const (
	RcloneVersion  = "v1.76.0"
	TransfersCloud = "4"
	CheckersCloud  = "8"
	TransfersNAS   = "4"
	CheckersNAS    = "4"
	StatsInterval  = "1m"
	// StallLines is how many identical stats lines (one a minute) end a StallWatch step as stalled: 3 hours.
	// While rclone hashes one file (the --track-renames map and source side, the comparison after a copy, the
	// MD5 before a cloud upload) no counter moves and `checking`/`transferring` may be empty (measured with
	// the pinned rclone, review R1-2). At about 50 s per GB (ARCHITECTURE s12) 3 hours covers a file of about
	// 200 GB; a real hang is still ended, and the hard deadline and the no-output limit stay as backstops.
	StallLines       = 180
	StepLimitVersion = 30 * time.Second
	StepLimitProbe   = 5 * time.Minute
	StepLimitMarker  = 5 * time.Minute
	StepLimitSize    = 60 * time.Minute
	OutputCap        = 64 * 1024 * 1024
	LogTailPoll      = time.Second
	MaxLogLineBytes  = 1024 * 1024
	FinalErrorsKept  = 1000
)

// WholeDriveExcludes are the frozen exclusions added in whole_drive mode (03 s9).
var WholeDriveExcludes = []string{
	"/$RECYCLE.BIN/**",
	"/System Volume Information/**",
	"/pagefile.sys",
	"/hiberfil.sys",
	"/swapfile.sys",
	"/DumpStack.log.tmp",
}

// OfficeTempExcludes are the names never backed up (CORE-11): Office lock files, Word temp files, Windows
// thumbnail and folder-setting files. A pattern without a leading '/' matches the name at any depth.
var OfficeTempExcludes = []string{"~$*", "~WRL*.tmp", "Thumbs.db", "desktop.ini"}

// ProbeExcludes are the destination test files AAM itself writes and deletes at the destination root: the run's
// test write (runner testWrite), the setup write canary and the cloud install probe (setup, doctor). A leftover
// one (a write that could not be deleted) is never synced, counted, compared or restored; in whole-drive mode the
// destination root is the synced tree, so without this the next sync would delete it or move it to `_versions`.
// Anchored at the root and starting with ".aam", so no client file is hidden.
var ProbeExcludes = []string{"/.aam_write_test_*", "/.aam-install-canary-*", "/.aam-install-probe"}

// LockedTexts are the Win32 sharing/lock error substrings (03 s9).
var LockedTexts = []string{
	"being used by another process",
	"another process has locked a portion of the file",
}

var (
	ErrBadArgs    = errors.New("rclone: bad arguments")
	ErrBadRequest = errors.New("rclone: bad request")
	ErrUnparsable = errors.New("rclone: unparsable output")
)

// TreeOpts controls tree-wide filter flags.
type TreeOpts struct {
	WholeDrive bool
}

// TransferArgs configures BuildTransfer.
type TransferArgs struct {
	Kind        Kind
	Src         string
	Remote      string
	RunDir      string
	Tree        TreeOpts
	MaxDuration time.Duration
	BwLimit     string
	BackupDir   string
	// ExcludeFrom is the path of an exclude file (the skip rerun, BuildExcludeList). Empty adds nothing.
	ExcludeFrom string
	// LogStep names the JSON log (<runDir>\<LogStep>.rclone.jsonl). Empty means "transfer"; the skip rerun uses
	// "rerun" so that each attempt has its own log and its own evidence.
	LogStep string
}

// LogPath returns <runDir>\<step>.rclone.jsonl.
func LogPath(runDir, step string) string {
	return filepath.Join(runDir, step+".rclone.jsonl")
}

// MarkerPath returns the canonical path to .AAM_TARGET_MOUNTED for k.
func MarkerPath(k Kind, root string) string {
	if k == KindGCS {
		return strings.TrimRight(root, "/") + "/" + target.MarkerName
	}
	return strings.TrimRight(root, `\`) + `\` + target.MarkerName
}

func validateKindAndRunDir(k Kind, runDir string) error {
	if k != KindGCS && k != KindSMB {
		return fmt.Errorf("%w: unknown kind %q", ErrBadArgs, k)
	}
	if runDir == "" || !filepath.IsAbs(runDir) {
		return fmt.Errorf("%w: runDir %q must be absolute", ErrBadArgs, runDir)
	}
	return nil
}

func appendLog(args []string, runDir, step string) []string {
	return append(args, "--use-json-log", "--log-file", LogPath(runDir, step), "--log-level", "INFO")
}

func appendStats(args []string) []string {
	return append(args, "--stats", StatsInterval, "--stats-log-level", "NOTICE")
}

// appendNet is the net block of the cheap read-only probes and the small marker commands: 3 attempts
// 30 s apart, because a probe that fails once on a flaky network should be tried again.
func appendNet(args []string) []string {
	return append(args, "--retries", "3", "--retries-sleep", "30s", "--low-level-retries", "10", "--timeout", "5m", "--contimeout", "60s")
}

// appendNetTransfer is the net block of the transfer commands (sync, checks, restore): one attempt and a short
// sleep. A repeated attempt of a whole sync only repeats the same errors (local exp, finding 5), and rclone
// sleeps after the last attempt too, so the sleep is short. Timeouts and low-level retries are unchanged.
func appendNetTransfer(args []string) []string {
	return append(args, "--retries", "1", "--retries-sleep", "5s", "--low-level-retries", "10", "--timeout", "5m", "--contimeout", "60s")
}

// appendTreeNoFilter is for commands that read an explicit file list (--files-from-raw cannot be combined
// with any filter). There is no --modify-window: rclone probes each filesystem's real precision, and a fixed
// 2 s window hid same-size changes (local exp, finding 12).
func appendTreeNoFilter(args []string) []string {
	return append(args, "--skip-links")
}

// appendTree adds the tree filter: the marker, AAM's own test files (ProbeExcludes), the office temp names and,
// in whole-drive mode, the system files. Rules without a leading '/' match at any depth; "/x" matches only at the root. --ignore-case makes
// every --exclude and --exclude-from rule match in any letter case (filters are case-sensitive by default), so
// $Recycle.Bin and Thumbs.db are caught however they are written. It does not change --files-from lists and
// it is not --ignore-case-sync. A side effect: an exclude-from rule for "/a.txt" also matches "/A.txt".
func appendTree(args []string, t TreeOpts) []string {
	args = appendTreeNoFilter(args)
	args = append(args, "--exclude", "/"+target.MarkerName)
	for _, ex := range ProbeExcludes {
		args = append(args, "--exclude", ex)
	}
	for _, ex := range OfficeTempExcludes {
		args = append(args, "--exclude", ex)
	}
	if t.WholeDrive {
		for _, ex := range WholeDriveExcludes {
			args = append(args, "--exclude", ex)
		}
	}
	return append(args, "--ignore-case")
}

// appendExcludeFrom adds --exclude-from for a non-empty file path.
func appendExcludeFrom(args []string, file string) []string {
	if file == "" {
		return args
	}
	return append(args, "--exclude-from", file)
}

func appendTargetX(args []string, k Kind) []string {
	if k == KindGCS {
		return append(args, "--fast-list", "--checkers", CheckersCloud)
	}
	return append(args, "--ignore-case-sync", "--checkers", CheckersNAS)
}

// BuildVersion returns row 1 argv.
func BuildVersion() []string {
	return []string{"version"}
}

func isUNCShareRoot(p string) bool {
	if !strings.HasPrefix(p, `\\`) {
		return false
	}
	rest := p[2:]
	return strings.Count(rest, `\`) == 1 && !strings.HasSuffix(rest, `\`)
}

// BuildProbe returns row 2 argv.
func BuildProbe(k Kind, root, runDir string) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if root == "" {
		return nil, fmt.Errorf("%w: empty root", ErrBadArgs)
	}
	if k == KindSMB && isUNCShareRoot(root) {
		// rclone v1.76.0 lsjson hangs on a bare \\host\share UNC root without a trailing backslash.
		root += `\`
	}
	args := []string{"lsjson", root, "--max-depth", "1", "--no-mimetype"}
	args = appendLog(args, runDir, "probe")
	args = appendNet(args)
	return args, nil
}

// BuildProbeObjectWrite returns the zero-byte probe copy of doctor row 23: copyto of the empty local file src to dst.
func BuildProbeObjectWrite(k Kind, src, dst, runDir string) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if src == "" || dst == "" {
		return nil, fmt.Errorf("%w: empty src or dst", ErrBadArgs)
	}
	args := []string{"copyto", src, dst}
	if k == KindGCS {
		args = append(args, "--gcs-no-check-bucket")
	}
	args = appendLog(args, runDir, "probe_object")
	args = appendNet(args)
	return args, nil
}

// BuildProbeObjectDelete returns the deletefile of the doctor probe object (row 23).
func BuildProbeObjectDelete(k Kind, dst, runDir string) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if dst == "" {
		return nil, fmt.Errorf("%w: empty dst", ErrBadArgs)
	}
	args := []string{"deletefile", dst}
	args = appendLog(args, runDir, "probe_object_delete")
	args = appendNet(args)
	return args, nil
}

// BuildMarkerRead returns row 3 argv.
func BuildMarkerRead(k Kind, root, runDir string) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if root == "" {
		return nil, fmt.Errorf("%w: empty root", ErrBadArgs)
	}
	args := []string{"cat", MarkerPath(k, root)}
	args = appendLog(args, runDir, "marker_read")
	args = appendNet(args)
	return args, nil
}

// BuildMarkerWrite returns row 14 argv.
func BuildMarkerWrite(k Kind, root, runDir string) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if root == "" {
		return nil, fmt.Errorf("%w: empty root", ErrBadArgs)
	}
	args := []string{"copyto", filepath.Join(runDir, "marker.json"), MarkerPath(k, root)}
	if k == KindGCS {
		args = append(args, "--gcs-no-check-bucket")
	}
	args = appendLog(args, runDir, "marker_write")
	args = appendNet(args)
	return args, nil
}

// BuildSize returns row 4 argv.
func BuildSize(k Kind, remote, runDir string, t TreeOpts) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if remote == "" {
		return nil, fmt.Errorf("%w: empty remote", ErrBadArgs)
	}
	args := []string{"size", "--json", remote}
	args = appendLog(args, runDir, "size")
	args = appendNet(args)
	args = appendTree(args, t)
	args = appendTargetX(args, k)
	return args, nil
}

// BuildTransfer returns the transfer argv (rows 6-9; the COPY_ONLY rows are gone, P43).
func BuildTransfer(a TransferArgs) ([]string, error) {
	if err := validateKindAndRunDir(a.Kind, a.RunDir); err != nil {
		return nil, err
	}
	if a.Src == "" || a.Remote == "" {
		return nil, fmt.Errorf("%w: empty src or remote", ErrBadArgs)
	}
	if a.MaxDuration < time.Second {
		return nil, fmt.Errorf("%w: MaxDuration %v < 1s", ErrBadArgs, a.MaxDuration)
	}
	if a.Kind == KindSMB && a.BackupDir == "" {
		return nil, fmt.Errorf("%w: smb requires BackupDir", ErrBadArgs)
	}
	if a.Kind == KindGCS && a.BackupDir != "" {
		return nil, fmt.Errorf("%w: gcs must not set BackupDir", ErrBadArgs)
	}

	// Always rclone sync, with no --max-delete: deletions are applied in the same run (P43).
	args := []string{"sync", a.Src, a.Remote}
	durS := strconv.FormatInt(int64(a.MaxDuration/time.Second), 10) + "s"
	// No --check-first (P174): a cut-off run left changed files missing from main (E1).
	args = append(args, "--max-duration", durS, "--cutoff-mode", "SOFT")

	if a.Kind == KindGCS {
		// --track-renames on GCS renames by server-side copy, no re-upload (P174, track_renames_gcs experiment).
		args = append(args, "--transfers", TransfersCloud, "--gcs-no-check-bucket", "--gcs-storage-class", "STANDARD", "--buffer-size", "64M", "--track-renames")
	} else {
		args = append(args, "--transfers", TransfersNAS, "--track-renames", "--delete-after")
		args = append(args, "--create-empty-src-dirs", "--backup-dir", a.BackupDir)
		// A distinctive partial name, so the cleanup before each NAS sync can find a killed run's leftovers
		// (BuildPartialCleanup, partials.go).
		args = append(args, "--partial-suffix", PartialSuffix)
	}

	if a.BwLimit != "" {
		args = append(args, "--bwlimit", a.BwLimit)
	}
	logStep := a.LogStep
	if logStep == "" {
		logStep = "transfer"
	}
	args = appendLog(args, a.RunDir, logStep)
	args = appendStats(args)
	args = appendNetTransfer(args)
	args = appendTree(args, a.Tree)
	args = appendExcludeFrom(args, a.ExcludeFrom)
	args = appendTargetX(args, a.Kind)
	return args, nil
}

// BuildCheck returns rows 10 (gcs) and 11 (smb) argv for the daily post-transfer check.
// Used by tests only; no product code calls it.
func BuildCheck(k Kind, src, remote, runDir string, t TreeOpts) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if src == "" || remote == "" {
		return nil, fmt.Errorf("%w: empty src or remote", ErrBadArgs)
	}
	// Both targets compare the files just copied (copied.txt) by hash; the cloud no longer uses --size-only
	// (GCS and local share MD5, so the content is compared). rclone refuses --files-from-raw combined with
	// any --exclude filter, so there is no tree filter and no --ignore-case here: the list is explicit.
	args := []string{"check", src, remote, "--one-way", "--files-from-raw", filepath.Join(runDir, "copied.txt")}
	args = append(args, "--combined", filepath.Join(runDir, "diff.txt"))
	args = appendLog(args, runDir, "check")
	args = appendStats(args)
	args = appendNetTransfer(args)
	args = appendTreeNoFilter(args)
	args = appendTargetX(args, k)
	return args, nil
}

// BuildAudit returns rows 12 (gcs) and 13 (smb) argv for the weekly audit check.
// The check is two-way unless oneWay is set; --one-way then sits right after the diff path.
// A non-empty excludeFrom adds `--exclude-from` after the tree filter, the flag and file format of the skip rerun
// (P184: the weekly check skips the names the rerun skips; build the file with BuildExcludeList).
func BuildAudit(k Kind, src, remote, runDir string, t TreeOpts, oneWay bool, excludeFrom string) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if src == "" || remote == "" {
		return nil, fmt.Errorf("%w: empty src or remote", ErrBadArgs)
	}
	args := []string{"check", src, remote, "--combined", filepath.Join(runDir, "diff.txt")}
	if oneWay {
		args = append(args, "--one-way")
	}
	args = appendLog(args, runDir, "audit")
	args = appendStats(args)
	args = appendNetTransfer(args)
	args = appendTree(args, t)
	args = appendExcludeFrom(args, excludeFrom)
	args = appendTargetX(args, k)
	return args, nil
}

// BuildRestore returns row 15 argv (restore copy, never overwrites: --ignore-existing).
// folder is relative to remote and dest; "" leaves both unchanged. Otherwise the remote side is
// joined with '/' (object names, backslashes converted) and the local dest side with '\'.
func BuildRestore(k Kind, remote, folder, dest, runDir string, t TreeOpts) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if remote == "" || dest == "" {
		return nil, fmt.Errorf("%w: empty remote or dest", ErrBadArgs)
	}
	src, dst := remote, dest
	if folder != "" {
		if !restoreFolderOK(folder) {
			return nil, fmt.Errorf("%w: restore folder %q must be relative and must not contain ..", ErrBadArgs, folder)
		}
		rel := strings.ReplaceAll(folder, `\`, "/")
		src = strings.TrimRight(remote, "/") + "/" + rel
		dst = strings.TrimRight(dest, `\`) + `\` + strings.ReplaceAll(rel, "/", `\`)
	}
	args := []string{"copy", src, dst, "--ignore-existing"}
	args = appendLog(args, runDir, "restore")
	args = appendStats(args)
	args = appendNetTransfer(args)
	args = appendTree(args, t)
	args = appendTargetX(args, k)
	return args, nil
}

// BuildRestoreList returns the restore_list argv (spec 23 s7, PROPOSED row 16): one level of folders
// under path. Exit 3 means the path is missing; the caller maps it.
func BuildRestoreList(k Kind, path, runDir string) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if path == "" {
		return nil, fmt.Errorf("%w: empty path", ErrBadArgs)
	}
	args := []string{"lsjson", path, "--max-depth", "1", "--dirs-only", "--no-mimetype"}
	args = appendLog(args, runDir, "restore_list")
	args = appendNet(args)
	return args, nil
}

// restoreFolderOK rejects absolute, drive-qualified and parent-escaping restore folders.
func restoreFolderOK(folder string) bool {
	f := strings.ReplaceAll(folder, `\`, "/")
	if strings.HasPrefix(f, "/") || strings.Contains(f, ":") {
		return false
	}
	for _, seg := range strings.Split(f, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}
