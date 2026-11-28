package app

import (
	"aam/internal/paths"
	"aam/internal/winsys"
)

// RunService is the SCM entry point called by the CLI when running as a Windows service.
func RunService() int {
	p, err := paths.Resolve()
	if err != nil {
		return 1
	}
	err = winsys.RunService(winsys.ServiceName, func(args []string, r <-chan winsys.ChangeRequest, s chan<- winsys.Status) (bool, uint32) {
		return Execute(Options{Paths: p}, args, r, s)
	})
	if err != nil {
		return 1
	}
	return 0
}
