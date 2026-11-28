// Package fakeclock provides a deterministic controllable clock for tests.
package fakeclock

import (
	"context"
	"sync"
	"time"
)

type sleeper struct {
	wakeAt time.Time
	ch     chan struct{}
}

// Clock is a thread-safe controllable clock.
type Clock struct {
	mu       sync.Mutex
	now      time.Time
	sleepers []*sleeper
}

// New creates a Clock initialized to start.
func New(start time.Time) *Clock {
	return &Clock{now: start}
}

// Now returns the current fake time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Set moves the clock to t (forward or backward) and wakes any due sleepers.
func (c *Clock) Set(t time.Time) {
	c.mu.Lock()
	c.now = t
	c.wakeDueLocked()
	c.mu.Unlock()
}

// Advance moves the clock forward by d and wakes any due sleepers.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.wakeDueLocked()
	c.mu.Unlock()
}

func (c *Clock) wakeDueLocked() {
	kept := c.sleepers[:0]
	for _, s := range c.sleepers {
		if !c.now.Before(s.wakeAt) {
			close(s.ch)
		} else {
			kept = append(kept, s)
		}
	}
	c.sleepers = kept
}

// Pending returns the number of goroutines currently blocked in Sleep.
func (c *Clock) Pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.sleepers)
}

// Sleep blocks until the fake clock advances by d or ctx is cancelled.
func (c *Clock) Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	c.mu.Lock()
	s := &sleeper{wakeAt: c.now.Add(d), ch: make(chan struct{})}
	c.sleepers = append(c.sleepers, s)
	c.mu.Unlock()

	select {
	case <-s.ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
