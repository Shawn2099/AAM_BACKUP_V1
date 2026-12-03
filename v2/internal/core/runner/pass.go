// Package runner executes backup passes, manages the DB run queue, and coordinates workers.
package runner

import (
	"context"

	"aam/internal/rclone"
)

// RcloneRunner abstracts *rclone.Tool for runner.
type RcloneRunner interface {
	Run(ctx context.Context, req rclone.Request) (rclone.Result, error)
	CheckVersion(ctx context.Context, runDir string) (version string, fault string)
}
