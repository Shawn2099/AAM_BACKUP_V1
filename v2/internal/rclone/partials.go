package rclone

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// rclone's partial files on the NAS (docs/experiments/2026-12-04_partial_leftovers.md).
//
// rclone v1.76 writes each file to the NAS as `<name>.<8 lowercase hex><suffix>` and renames it into place when
// the copy is complete. The 8 hex digits are a fingerprint of the file (name, size, modification time), so the
// same file gets the same partial name on the next run. A killed rclone (power cut, hard kill) leaves these files
// in the year folder. The next sync lists them as extra files on the NAS and, with --delete-after, tries to move
// them into `_versions` after the copy phase; by then its own upload of the same file used and renamed the same
// partial name, so the move fails ("Couldn't move into backup dir ... cannot find the file") and the pass ends
// PARTIAL with exit 1. Before every NAS sync the runner therefore deletes the leftovers with rclone's own delete
// and a filter that matches only this pattern (BuildPartialCleanup).

// PartialSuffix is the partial suffix of every AAM command that writes into a NAS year folder (the sync and the
// repair copy). It is distinctive so that the cleanup pattern cannot match a client's own files in practice;
// rclone's default ".partial" is a common word. rclone allows up to 16 characters.
const PartialSuffix = ".aampartial"

// PartialFilter is the rclone --include rule of the cleanup: any name ending in `.<8 lowercase hex>.aampartial`,
// at any depth. `{{...}}` is a Go regular expression inside an rclone glob. Case-sensitive on purpose (no
// --ignore-case): rclone writes lowercase hex and the suffix exactly as given.
const PartialFilter = "*.{{[0-9a-f]{8}}}" + PartialSuffix

// partialName is PartialFilter for one file name, for tests and the Go-side oracle.
var partialName = regexp.MustCompile(`^.*\.[0-9a-f]{8}` + regexp.QuoteMeta(PartialSuffix) + `$`)

// IsPartialLeftover reports whether a file name (not a path) is one of rclone's AAM partial files.
func IsPartialLeftover(name string) bool {
	return partialName.MatchString(name)
}

// PartialCleanupStep is the request step and log name of the cleanup (<runDir>\partials.rclone.jsonl).
// PartialCleanupRetryStep is the cleanup before the live-drive retry (P175), with its own log: rclone appends to
// an existing log file, so a shared log would count the first cleanup's deletions again.
const (
	PartialCleanupStep      = "partials"
	PartialCleanupRetryStep = "live_retry_partials"
)

// BuildPartialCleanup returns `rclone delete <remote> --include <PartialFilter>`: it deletes only rclone's partial
// leftovers under remote (the year's folder in NAS main), never anything else, and never folders. NAS only: the
// cloud upload makes no partial files. Exit 3 means the folder does not exist yet (nothing to clean). step is
// PartialCleanupStep or PartialCleanupRetryStep; it names the log.
func BuildPartialCleanup(k Kind, remote, runDir, step string) ([]string, error) {
	if err := validateKindAndRunDir(k, runDir); err != nil {
		return nil, err
	}
	if k != KindSMB {
		return nil, fmt.Errorf("%w: partial cleanup is for the NAS only", ErrBadArgs)
	}
	if remote == "" {
		return nil, fmt.Errorf("%w: empty remote", ErrBadArgs)
	}
	if step != PartialCleanupStep && step != PartialCleanupRetryStep {
		return nil, fmt.Errorf("%w: partial cleanup step %q", ErrBadArgs, step)
	}
	args := []string{"delete", remote, "--include", PartialFilter}
	args = appendLog(args, runDir, step)
	args = appendNetTransfer(args)
	args = appendTreeNoFilter(args)
	return append(args, "--checkers", CheckersNAS), nil
}

// PartialCleanupResult is what the cleanup did.
type PartialCleanupResult struct {
	// Deleted are the partial files deleted (rclone's "Deleted" log lines), paths relative to the year folder.
	Deleted []string
	// NoFolder is true when the year folder does not exist yet (exit 3): nothing to clean.
	NoFolder bool
	// Err is why the cleanup did not finish (spawn, kill, exit code, unreadable log); "" when it did.
	Err string
}

// ReadPartialCleanup reads the outcome of a finished cleanup from its result and its log (<runDir>\<step>.rclone.jsonl).
func ReadPartialCleanup(res Result, runDir, step string) PartialCleanupResult {
	var out PartialCleanupResult
	if f, err := os.Open(LogPath(runDir, step)); err == nil {
		ev, perr := ParseRunEvidence(f)
		_ = f.Close()
		if perr == nil {
			out.Deleted = ev.CloudDeleted // msg "Deleted"; the name says cloud, the line is the same for any delete
		}
	}
	switch {
	case res.SpawnErr != nil:
		out.Err = "spawn: " + res.SpawnErr.Error()
	case res.Killed != "":
		out.Err = "killed_" + res.Killed
	case res.Exit == 3:
		out.NoFolder = true
	case res.Exit != 0:
		out.Err = fmt.Sprintf("exit_%d", res.Exit)
	}
	for _, d := range out.Deleted {
		// Defence in depth: rclone's filter chose these; a name outside the pattern means the filter is wrong.
		if !IsPartialLeftover(d[strings.LastIndex(d, "/")+1:]) {
			out.Err = "deleted a name outside the partial pattern: " + d
		}
	}
	return out
}
