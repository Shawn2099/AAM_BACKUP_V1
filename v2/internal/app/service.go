package app

import (
	"aam/internal/lab"
	"aam/internal/winsys"
)

// RunService is the SCM entry point called by the CLI when running as a Windows service.
func RunService() int {
	// A lab file that is named but bad refuses the start here (ResolvePaths): no fallback to production.
	p, err := ResolvePaths()
	if err != nil {
		return 1
	}
	err = winsys.RunService(winsys.ServiceName, func(args []string, r <-chan winsys.ChangeRequest, s chan<- winsys.Status) (bool, uint32) {
		return Execute(Options{Paths: p, Now: lab.NowFunc()}, args, r, s)
	})
	if err != nil {
		return 1
	}
	return 0
}
