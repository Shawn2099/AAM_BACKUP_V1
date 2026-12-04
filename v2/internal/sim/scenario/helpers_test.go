//go:build sim

package scenario

import "time"

func timeH(h int) time.Duration { return time.Duration(h) * time.Hour }
