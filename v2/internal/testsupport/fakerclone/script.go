// Package main (fakerclone) is a scripted fake rclone.exe for component tests.
package main

import (
	"encoding/json"
	"os"
	"strings"
)

// StatsSpec configures periodic stats lines emitted by fakerclone.
type StatsSpec struct {
	EveryMS   int   `json:"every_ms"`
	Count     int   `json:"count"`
	BytesStep int64 `json:"bytes_step"`
}

// FileSpec describes a file written by fakerclone during execution.
type FileSpec struct {
	Path string `json:"path"`
	Body string `json:"body"`
}

// Rule defines one matching rule in a fakerclone script.
type Rule struct {
	Cmd         string           `json:"cmd"`
	ArgsContain []string         `json:"args_contain"`
	Times       int              `json:"times"`
	Exit        int              `json:"exit"`
	Stdout      string           `json:"stdout"`
	Stderr      string           `json:"stderr"`
	Log         []map[string]any `json:"log"`
	Stats       *StatsSpec       `json:"stats"`
	SleepMS     int              `json:"sleep_ms"`
	Hang        bool             `json:"hang"`
	WriteFiles  []FileSpec       `json:"write_files"`
	DeleteFiles []string         `json:"delete_files"`
	// IfExists and IfMissing make the rule match only while the file exists (or is missing). A test uses them as
	// the state of a fake destination (for example the marker file).
	IfExists  string `json:"if_exists"`
	IfMissing string `json:"if_missing"`
	// CopyArg1To copies the file named by the first argument after the command to this path (a fake copyto).
	CopyArg1To string `json:"copy_arg1_to"`
	// StdoutFile is written to stdout (after Stdout).
	StdoutFile string `json:"stdout_file"`
}

// Script is an ordered list of rules read from AAM_FAKERCLONE_SCRIPT.
type Script struct {
	Rules []Rule `json:"rules"`
}

func loadScript(path string) (Script, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Script{}, err
	}
	var s Script
	if err := json.Unmarshal(b, &s); err != nil {
		return Script{}, err
	}
	return s, nil
}

func matchesRule(r Rule, args []string) bool {
	if r.IfExists != "" {
		if _, err := os.Stat(r.IfExists); err != nil {
			return false
		}
	}
	if r.IfMissing != "" {
		if _, err := os.Stat(r.IfMissing); err == nil {
			return false
		}
	}
	if r.Cmd != "" {
		if len(args) == 0 || args[0] != r.Cmd {
			return false
		}
	}
	joined := strings.Join(args, "\x00")
	for _, sub := range r.ArgsContain {
		found := false
		for _, a := range args {
			if a == sub || strings.Contains(a, sub) {
				found = true
				break
			}
		}
		if !found && !strings.Contains(joined, sub) {
			return false
		}
	}
	return true
}
