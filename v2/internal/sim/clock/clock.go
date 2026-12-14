//go:build sim

// Package clock supplies lab time to the harness. The office model never reads the wall clock itself;
// the controller passes one of these in, so the same model runs in real time or time-lapse
// (HARNESS.md section 4).
package clock

import (
	"sync"
	"time"
)

// Clock is the lab clock.
type Clock interface {
	// Now returns the lab time.
	Now() time.Time
	// SleepUntil returns once the lab time is at or after t.
	SleepUntil(t time.Time)
}

// Real is the machine clock: lab time equals real time and waiting really waits.
type Real struct{}

// Now returns the real time.
func (Real) Now() time.Time { return time.Now() }

// SleepUntil sleeps until the real clock reaches t.
func (Real) SleepUntil(t time.Time) {
	if d := time.Until(t); d > 0 {
		time.Sleep(d)
	}
}

// Lapse is the time-lapse clock: lab time is the real clock plus an offset. Waiting moves the offset
// forward instead of sleeping, so real work still takes real time and only idle time is skipped.
type Lapse struct {
	mu     sync.Mutex
	offset time.Duration
}

// NewLapse returns a lapse clock whose lab time is start now.
func NewLapse(start time.Time) *Lapse {
	return &Lapse{offset: time.Until(start)}
}

// Now returns the lab time.
func (l *Lapse) Now() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return time.Now().Add(l.offset)
}

// SleepUntil moves the lab time forward to t at once if it is in the future.
func (l *Lapse) SleepUntil(t time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d := t.Sub(time.Now().Add(l.offset)); d > 0 {
		l.offset += d
	}
}

// Advance moves the lab time forward by d (d <= 0 does nothing).
func (l *Lapse) Advance(d time.Duration) {
	if d <= 0 {
		return
	}
	l.mu.Lock()
	l.offset += d
	l.mu.Unlock()
}

// Offset returns the current offset from the real clock.
func (l *Lapse) Offset() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.offset
}
