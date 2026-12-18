//go:build !windows

package main

import (
	"os"
	"syscall"
)

// processAlive says whether the process with this id still runs.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}
