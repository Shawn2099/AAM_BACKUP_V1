// Package runlog manages per-run log directories and commands.jsonl records.
package runlog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"aam/internal/buildinfo"
)

// ErrBadStep is returned when a step name is not in the frozen step list.
var ErrBadStep = errors.New("runlog: unknown step name")

var fyRe = regexp.MustCompile(`^FY[0-9]{2}-[0-9]{2}$`)

var validJobs = map[string]bool{
	"backup":         true,
	"weekly_audit":   true,
	"weekly_report":  true,
	"monthly_report": true,
	"maintenance":    true,
}

var validTargets = map[string]bool{
	"":      true,
	"cloud": true,
	"nas":   true,
}

var validSteps = map[string]bool{
	"version":      true,
	"probe":        true,
	"marker_read":  true,
	"marker_write": true,
	"size":         true,
	"dryrun":       true,
	"transfer":     true,
	"check":        true,
	"audit":        true,
}

var fixedFiles = map[string]bool{
	"run.jsonl":      true,
	"commands.jsonl": true,
	"diff.txt":       true,
	"copied.txt":     true,
	"locked.txt":     true,
	"marker.json":    true,
}

// Dir represents an open per-run directory under Root\run_logs.
type Dir struct {
	Path string
}

// Name computes the IST day folder and leaf folder name for a run.
func Name(startedAt time.Time, job, target, fy string, id int64) (day, leaf string) {
	t := startedAt.In(buildinfo.IST())
	day = t.Format("2006-01-02")
	hhmm := t.Format("1504")
	if target != "" {
		if fy != "" {
			leaf = fmt.Sprintf("%s_%s_%s_%s_%d", hhmm, job, target, fy, id)
		} else {
			leaf = fmt.Sprintf("%s_%s_%s_%d", hhmm, job, target, id)
		}
	} else {
		leaf = fmt.Sprintf("%s_%s_%d", hhmm, job, id)
	}
	return day, leaf
}

// Create validates inputs and creates the per-run directory idempotently.
func Create(runLogsDir string, startedAt time.Time, job, target, fy string, id int64) (Dir, error) {
	if !validJobs[job] {
		return Dir{}, fmt.Errorf("runlog: invalid job %q", job)
	}
	if !validTargets[target] {
		return Dir{}, fmt.Errorf("runlog: invalid target %q", target)
	}
	if fy != "" && !fyRe.MatchString(fy) {
		return Dir{}, fmt.Errorf("runlog: invalid fy %q", fy)
	}
	if id <= 0 {
		return Dir{}, fmt.Errorf("runlog: invalid id %d", id)
	}
	day, leaf := Name(startedAt, job, target, fy, id)
	full := filepath.Join(runLogsDir, day, leaf)
	abs, err := filepath.Abs(full)
	if err != nil {
		return Dir{}, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return Dir{}, fmt.Errorf("runlog: mkdir %s: %w", abs, err)
	}
	return Dir{Path: abs}, nil
}

// Open opens an existing per-run directory.
func Open(path string) (Dir, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Dir{}, err
	}
	if !info.IsDir() {
		return Dir{}, fmt.Errorf("runlog: %s is not a directory", path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return Dir{}, err
	}
	return Dir{Path: abs}, nil
}

// File returns the path to a frozen file inside the run directory.
func (d Dir) File(name string) (string, error) {
	if !fixedFiles[name] {
		return "", fmt.Errorf("runlog: unknown file %q", name)
	}
	return filepath.Join(d.Path, name), nil
}

// StepLog returns <step>.rclone.jsonl.
func (d Dir) StepLog(step string) (string, error) {
	if !validSteps[step] {
		return "", fmt.Errorf("%w: %q", ErrBadStep, step)
	}
	return filepath.Join(d.Path, step+".rclone.jsonl"), nil
}

// Stdout returns <step>.stdout.
func (d Dir) Stdout(step string) (string, error) {
	if !validSteps[step] {
		return "", fmt.Errorf("%w: %q", ErrBadStep, step)
	}
	return filepath.Join(d.Path, step+".stdout"), nil
}

// Stderr returns <step>.stderr.
func (d Dir) Stderr(step string) (string, error) {
	if !validSteps[step] {
		return "", fmt.Errorf("%w: %q", ErrBadStep, step)
	}
	return filepath.Join(d.Path, step+".stderr"), nil
}
