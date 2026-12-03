// Package target defines the L0 backup target interface, marker constants, and pass types.
package target

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// MarkerName is the frozen target identity marker file name (03 s10.2).
const MarkerName = ".AAM_TARGET_MOUNTED"

// MarkerInfo represents the parsed contents of .AAM_TARGET_MOUNTED.
type MarkerInfo struct {
	MarkerID   string `json:"marker_id"`
	Created    string `json:"created,omitempty"`
	Target     string `json:"target,omitempty"`
	AppVersion string `json:"app_version,omitempty"`
}

// Pass describes one backup pass (one FY folder or whole_drive).
type Pass struct {
	FY        string
	PassOrder int
	// Folder is the year's folder name at the destination (fy.PlanPass: the name fixed at the year's first
	// backup, P117, or the source folder's own name, FY-3). "" means the canonical FY.
	Folder string
}

// Dir is the destination folder of the pass under the target root: Folder, else FY ("" in whole mode).
func (p Pass) Dir() string {
	if p.Folder != "" {
		return p.Folder
	}
	return p.FY
}

// Probe holds the result of probing a target root.
type Probe struct {
	MarkerPresent bool
	Others        int
	RootMissing   bool
}

// DestCount holds destination file count and total bytes.
type DestCount struct {
	Files int64
	Bytes int64
}

// PrepareOptions configures Target.Prepare.
type PrepareOptions struct {
	NoWake bool
}

// FinishInput configures Target.Finish.
type FinishInput struct {
	OK bool
}

// FinishResult summarizes Target.Finish actions.
type FinishResult struct {
	Skipped string
}

// FaultError wraps a target failure with its AAM fault code and retryability.
type FaultError struct {
	Code      string
	Retryable bool
	Detail    string
	Err       error
}

func (e *FaultError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Detail, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Detail)
}

func (e *FaultError) Unwrap() error {
	return e.Err
}

// Target abstracts cloud (GCS) and nas (SMB) backup destinations.
type Target interface {
	Name() string
	Kind() string
	Root() string
	Remote(p Pass) string
	Env() []string
	Prepare(ctx context.Context, log *slog.Logger, o PrepareOptions) error
	FreeBytes(ctx context.Context) (int64, error)
	DestIsLocal(ctx context.Context, root string) (bool, error)
	Finish(ctx context.Context, in FinishInput) (FinishResult, error)
	RedactValues() []string
}

// Versioned is the optional interface of a NAS target (spec 07 s6.8.2). The runner type-asserts
// it: VersionsDir gives the rclone --backup-dir of one pass (the `_versions` folder of spec 12
// s6.7). A target that does not implement it (cloud) gets an empty BackupDir.
type Versioned interface {
	VersionsDir(fy string, syncStartedAt time.Time) string
}
