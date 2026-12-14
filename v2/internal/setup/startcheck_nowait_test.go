package setup

import (
	"context"
	"time"
)

// The #58 start check waits 5 s between checks; setup tests do not wait. A test that counts the waits sets
// startCheckSleep itself and puts this one back.
func init() {
	startCheckSleep = noWait
}

func noWait(context.Context, time.Duration) error { return nil }
