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
	RcloneVersion   = "v1.76.0"
	TransfersCloud  = "4"
	CheckersCloud   = "8"
	TransfersNAS    = "4"
	CheckersNAS     = "4"
	StatsInterval   = "1m"
	StallLines      = 30
	StepLimitVersion = 30 * time.Second
	StepLimitProbe   = 5 * time.Minute
	StepLimitMarker  = 5 * time.Minute
	StepLimitSize    = 60 * time.Minute
	StepLimitDryRun  = 60 * time.Minute
	OutputCap        = 64 * 1024 * 1024
	LogTailPoll      = time.Second
	MaxLogLineBytes  = 1024 * 1024
	FinalErrorsKept  = 1000
	MaxDeleteText    = "--max-delete threshold reached"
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
	Mode        string
	Src         string
	Remote      string
	RunDir      string
	Tree        TreeOpts
	MaxDelete   int64
	MaxDuration time.Duration
	BwLimit     string
	BackupDir   string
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

func appendNet(args []string) []string {
	return append(args, "--retries", "3", "--retries-sleep", "30s", "--low-level-retries", "10", "--timeout", "5m", "--contimeout", "60s")
}

func appendTreeNoFilter(args []string) []string {
	return append(args, "--modify-window", "2s", "--skip-links")
}

func appendTree(args []string, t TreeOpts) []string {
	args = appendTreeNoFilter(args)
	args = append(args, "--exclude", "/"+target.MarkerName)
	if t.WholeDrive {
		for _, ex := range WholeDriveExcludes {
			args = append(args, "--exclude", ex)
		}
	}
	return args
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

// BuildDryRun returns row 5 argv.
func BuildDryRun(k Kind, src, remote, runDir string, t TreeOpts) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if src == "" || remote == "" {
		return nil, fmt.Errorf("%w: empty src or remote", ErrBadArgs)
	}
	args := []string{"sync", src, remote, "--dry-run", "--track-renames"}
	args = appendLog(args, runDir, "dryrun")
	args = appendStats(args)
	args = appendNet(args)
	args = appendTree(args, t)
	args = appendTargetX(args, k)
	return args, nil
}

// BuildTransfer returns rows 6-9 argv.
func BuildTransfer(a TransferArgs) ([]string, error) {
	if err := validateKindAndRunDir(a.Kind, a.RunDir); err != nil {
		return nil, err
	}
	if a.Src == "" || a.Remote == "" {
		return nil, fmt.Errorf("%w: empty src or remote", ErrBadArgs)
	}
	if a.Mode != "SYNC" && a.Mode != "COPY_ONLY" {
		return nil, fmt.Errorf("%w: invalid mode %q", ErrBadArgs, a.Mode)
	}
	if a.MaxDuration < time.Second {
		return nil, fmt.Errorf("%w: MaxDuration %v < 1s", ErrBadArgs, a.MaxDuration)
	}
	if a.Mode == "SYNC" && a.MaxDelete < 0 {
		return nil, fmt.Errorf("%w: negative MaxDelete %d", ErrBadArgs, a.MaxDelete)
	}
	if a.Kind == KindSMB && a.BackupDir == "" {
		return nil, fmt.Errorf("%w: smb requires BackupDir", ErrBadArgs)
	}
	if a.Kind == KindGCS && a.BackupDir != "" {
		return nil, fmt.Errorf("%w: gcs must not set BackupDir", ErrBadArgs)
	}

	verb := "sync"
	if a.Mode == "COPY_ONLY" {
		verb = "copy"
	}
	args := []string{verb, a.Src, a.Remote}
	if a.Mode == "SYNC" {
		args = append(args, "--max-delete", strconv.FormatInt(a.MaxDelete, 10))
	}
	durS := strconv.FormatInt(int64(a.MaxDuration/time.Second), 10) + "s"
	args = append(args, "--max-duration", durS, "--cutoff-mode", "SOFT", "--check-first")

	if a.Kind == KindGCS {
		args = append(args, "--transfers", TransfersCloud, "--gcs-no-check-bucket", "--gcs-storage-class", "STANDARD", "--buffer-size", "64M")
	} else {
		args = append(args, "--transfers", TransfersNAS)
		if a.Mode == "SYNC" {
			args = append(args, "--track-renames", "--delete-after")
		}
		args = append(args, "--create-empty-src-dirs", "--backup-dir", a.BackupDir)
	}

	if a.BwLimit != "" {
		args = append(args, "--bwlimit", a.BwLimit)
	}
	args = appendLog(args, a.RunDir, "transfer")
	args = appendStats(args)
	args = appendNet(args)
	args = appendTree(args, a.Tree)
	args = appendTargetX(args, a.Kind)
	return args, nil
}

// BuildCheck returns rows 10 (gcs) and 11 (smb) argv for the daily post-transfer check.
func BuildCheck(k Kind, src, remote, runDir string, t TreeOpts) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if src == "" || remote == "" {
		return nil, fmt.Errorf("%w: empty src or remote", ErrBadArgs)
	}
	args := []string{"check", src, remote, "--one-way"}
	if k == KindGCS {
		args = append(args, "--size-only")
	} else {
		args = append(args, "--files-from-raw", filepath.Join(runDir, "copied.txt"))
	}
	args = append(args, "--combined", filepath.Join(runDir, "diff.txt"))
	args = appendLog(args, runDir, "check")
	args = appendStats(args)
	args = appendNet(args)
	if k == KindSMB {
		// rclone refuses --files-from-raw combined with any --exclude filter.
		args = appendTreeNoFilter(args)
	} else {
		args = appendTree(args, t)
	}
	args = appendTargetX(args, k)
	return args, nil
}

// BuildAudit returns rows 12 (gcs) and 13 (smb) argv for the weekly audit check.
// The check is two-way unless oneWay is set; --one-way then sits right after the diff path.
func BuildAudit(k Kind, src, remote, runDir string, t TreeOpts, oneWay bool) ([]string, error) {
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
	args = appendNet(args)
	args = appendTree(args, t)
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
	args = appendNet(args)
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
