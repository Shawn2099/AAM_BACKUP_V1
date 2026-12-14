package cli

import (
	"fmt"

	"aam/internal/buildinfo"
	"aam/internal/rclone"
)

func cmdVersion(env Env, args []string) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprintln(env.Stdout, "Usage: aam version")
		return ExitOK
	}
	if len(args) > 0 {
		fmt.Fprintf(env.Stderr, "unexpected arguments: %v\n", args)
		return ExitUsage
	}
	fmt.Fprintf(env.Stdout, "%s (expected rclone %s)\n", buildinfo.String(), rclone.RcloneVersion)
	return ExitOK
}
