package app

import (
	"context"
	"testing"
	"time"

	"aam/internal/store"
)

type hangDB struct{}

func (hangDB) Running(ctx context.Context) ([]store.Run, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// The stop path must not wait for a stuck database read.
func TestRunningRowsAttrsIsBounded(t *testing.T) {
	start := time.Now()
	attrs := runningRowsAttrs(hangDB{}, 50*time.Millisecond)
	if time.Since(start) > 2*time.Second {
		t.Fatal("read was not bounded by the timeout")
	}
	if len(attrs) != 2 || attrs[0] != "running_rows_err" {
		t.Fatalf("attrs = %v", attrs)
	}
}
