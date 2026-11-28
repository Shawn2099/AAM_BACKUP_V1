// Package target defines the L0 backup target interface, marker constants, and pass types.
package target

import (
	"context"
	"fmt"
	"log/slog"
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
