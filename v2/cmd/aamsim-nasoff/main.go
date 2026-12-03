//go:build sim

// Command aamsim-nasoff is the lab stand-in for shutdown.exe (docs/HARNESS.md, rule 3 and "Lab build
// safety"). A lab build starts it in place of shutdown.exe with the same arguments. It never shuts
// anything down: it records its exact arguments in the lane folder, tells the NAS actor, and exits with
// the code the NAS actor's current mode asks for (0 accepted; 5 refused; 0 for "accepted but stays on").
//
// It refuses (exit 87, ERROR_INVALID_PARAMETER) arguments without /m: the stand-in never acts on the
// machine it runs on.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"aam/internal/sim/nasoff"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	dir, err := laneDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "aamsim-nasoff:", err)
		return 1
	}
	mode := nasoff.ReadMode(dir)
	call := nasoff.Call{Real: time.Now(), Args: args, Mode: mode.Mode, PID: os.Getpid(), PPID: os.Getppid()}
	if _, perr := nasoff.Parse(args); perr != nil {
		call.Mode, call.Exit = "bad_arguments: "+perr.Error(), 87
		_ = nasoff.Record(dir, call)
		fmt.Fprintln(os.Stderr, "aamsim-nasoff:", perr)
		return 87
	}
	switch mode.Mode {
	case nasoff.Refused:
		call.Exit = mode.Exit
	default:
		call.Exit = 0
	}
	if err := nasoff.Record(dir, call); err != nil {
		fmt.Fprintln(os.Stderr, "aamsim-nasoff: record:", err)
		return 1
	}
	return call.Exit
}

func laneDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(exe), nasoff.ConfigName))
	if err != nil {
		return "", fmt.Errorf("no %s beside the stand-in: %w", nasoff.ConfigName, err)
	}
	var c nasoff.Config
	if err := json.Unmarshal(b, &c); err != nil || c.Dir == "" {
		return "", fmt.Errorf("%s: no dir", nasoff.ConfigName)
	}
	return c.Dir, nil
}
