package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

// ErrLockHeld is returned by AcquireLock when another process holds backup.lock.
var ErrLockHeld = errors.New("runner: backup.lock is held by another process")

// Lock holds an exclusive OS-level flock on run\backup.lock.
type Lock struct {
	fl *flock.Flock
}

// AcquireLock attempts a non-blocking exclusive lock on Root\run\backup.lock.
func (r *Runner) AcquireLock() (*Lock, error) {
	return AcquireLockAt(r.d.Paths.Lock())
}

// AcquireLockAt is AcquireLock without a Runner. The foreground `aam run` takes the lock before it opens the
// store (22 s6.2 step 4), so it cannot build a Runner first.
func AcquireLockAt(lockPath string) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o750); err != nil {
		return nil, err
	}
	fl := flock.New(lockPath)
	locked, err := fl.TryLock()
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, ErrLockHeld
	}
	return &Lock{fl: fl}, nil
}

// AcquireLockWait polls AcquireLock every TickInterval until acquired or ctx is cancelled.
func (r *Runner) AcquireLockWait(ctx context.Context) (*Lock, error) {
	for {
		lk, err := r.AcquireLock()
		if err == nil {
			return lk, nil
		}
		if !errors.Is(err, ErrLockHeld) {
			return nil, err
		}
		t := time.NewTimer(TickInterval)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}

// Release unlocks and closes the lock file (used by tests and foreground CLI).
func (l *Lock) Release() error {
	if l == nil || l.fl == nil {
		return nil
	}
	return l.fl.Unlock()
}
