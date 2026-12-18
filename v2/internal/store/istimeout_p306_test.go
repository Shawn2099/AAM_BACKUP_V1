package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// P306: a database that did not answer in time is told apart from a damaged one.
func TestIsTimeout(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{nil, false},
		{fmt.Errorf("store: quick_check: %w", context.DeadlineExceeded), true},
		{errors.New("store: quick_check: context deadline exceeded"), true}, // the text the trial box logged
		{fmt.Errorf("store: quick_check: %w", context.Canceled), true},
		{errors.New("interrupted (9)"), true},
		{errors.New("database is locked (5)"), true},
		{errors.New("database table is locked (6)"), true},
		{ErrCorruptNoBackup, false},
		{fmt.Errorf("%w: quick_check: *** in database main ***", errCorrupt), false},
		{fmt.Errorf("x: %w", errors.Join(ErrCorruptNoBackup, context.DeadlineExceeded)), false},
		{ErrNoDatabase, false},
		{ErrReaderVersion, false},
		{errors.New("disk I/O error (10)"), false},
		{errors.New("database disk image is malformed (11)"), false},
	}
	for _, c := range cases {
		if got := IsTimeout(c.err); got != c.want {
			t.Errorf("IsTimeout(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}
