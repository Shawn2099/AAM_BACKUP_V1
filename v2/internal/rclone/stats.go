package rclone

import "time"

// Stats mirrors rclone's JSON stats object (03 s13.4).
type Stats struct {
	Bytes          int64
	Checks         int64
	Deletes        int64
	DeletedDirs    int64
	Errors         int64
	Listed         int64
	Renames        int64
	TotalBytes     int64
	TotalChecks    int64
	TotalTransfers int64
	Transfers      int64
	Transferring   int64
	FatalError     bool
	RetryError     bool
	ElapsedTime    float64
}

// Progress is the throttled progress snapshot emitted to Handler.Progress.
type Progress struct {
	Bytes          int64
	Checks         int64
	Transfers      int64
	Deletes        int64
	Renames        int64
	Listed         int64
	TotalBytes     int64
	TotalTransfers int64
	At             time.Time
}

// ProgressOf builds a Progress snapshot from Stats.
func ProgressOf(s Stats, at time.Time) Progress {
	return Progress{
		Bytes:          s.Bytes,
		Checks:         s.Checks,
		Transfers:      s.Transfers,
		Deletes:        s.Deletes,
		Renames:        s.Renames,
		Listed:         s.Listed,
		TotalBytes:     s.TotalBytes,
		TotalTransfers: s.TotalTransfers,
		At:             at,
	}
}

type progressTuple struct {
	bytes, checks, transfers, deletes, renames, listed int64
}

// StallDetector triggers when limit consecutive stats lines have an identical progress tuple.
type StallDetector struct {
	limit     int
	hasBase   bool
	baseline  progressTuple
	unchanged int
}

// NewStallDetector creates a StallDetector with threshold limit.
func NewStallDetector(limit int) *StallDetector {
	return &StallDetector{limit: limit}
}

// Observe updates the detector with s and returns true once unchanged >= limit.
func (d *StallDetector) Observe(s Stats) bool {
	cur := progressTuple{
		bytes:     s.Bytes,
		checks:    s.Checks,
		transfers: s.Transfers,
		deletes:   s.Deletes,
		renames:   s.Renames,
		listed:    s.Listed,
	}
	if !d.hasBase {
		d.hasBase = true
		d.baseline = cur
		d.unchanged = 0
		return false
	}
	if cur == d.baseline {
		d.unchanged++
		return d.unchanged >= d.limit
	}
	d.baseline = cur
	d.unchanged = 0
	return false
}
