package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type callRecord struct {
	Argv     []string `json:"argv"`
	EnvNames []string `json:"env_names"`
}

func main() {
	args := os.Args[1:]
	if callsPath := os.Getenv("AAM_FAKERCLONE_CALLS"); callsPath != "" {
		recordCall(callsPath, args)
	}

	scriptPath := os.Getenv("AAM_FAKERCLONE_SCRIPT")
	if scriptPath == "" {
		fmt.Fprintln(os.Stderr, "fakerclone: AAM_FAKERCLONE_SCRIPT not set")
		os.Exit(99)
	}
	script, err := loadScript(scriptPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fakerclone: load script: %v\n", err)
		os.Exit(99)
	}

	statePath := scriptPath + ".state"
	counts := loadCounts(statePath)

	matchedIdx := -1
	for i, r := range script.Rules {
		if r.Times > 0 && counts[i] >= r.Times {
			continue
		}
		if matchesRule(r, args) {
			matchedIdx = i
			break
		}
	}
	if matchedIdx < 0 {
		fmt.Fprintf(os.Stderr, "fakerclone: no rule matched argv: %v\n", args)
		os.Exit(98)
	}
	counts[matchedIdx]++
	saveCounts(statePath, counts)

	rule := script.Rules[matchedIdx]
	if rule.SleepMS > 0 {
		time.Sleep(time.Duration(rule.SleepMS) * time.Millisecond)
	}
	if rule.Stdout != "" {
		_, _ = os.Stdout.WriteString(rule.Stdout)
	}
	if rule.StdoutFile != "" {
		if b, err := os.ReadFile(rule.StdoutFile); err == nil {
			_, _ = os.Stdout.Write(b)
		}
	}
	if rule.CopyArg1To != "" && len(args) > 1 {
		if b, err := os.ReadFile(args[1]); err == nil {
			_ = os.MkdirAll(filepath.Dir(rule.CopyArg1To), 0o750)
			_ = os.WriteFile(rule.CopyArg1To, b, 0o644)
		}
	}
	if rule.Stderr != "" {
		_, _ = os.Stderr.WriteString(rule.Stderr)
	}

	logPath := findFlagValue(args, "--log-file")
	if logPath != "" && (len(rule.Log) > 0 || rule.Stats != nil) {
		if err := os.MkdirAll(filepath.Dir(logPath), 0o750); err == nil {
			f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
			if err == nil {
				for _, entry := range rule.Log {
					if b, err := json.Marshal(entry); err == nil {
						_, _ = f.Write(append(b, '\n'))
					}
				}
				if rule.Stats != nil {
					for i := 0; i < rule.Stats.Count; i++ {
						if i > 0 && rule.Stats.EveryMS > 0 {
							time.Sleep(time.Duration(rule.Stats.EveryMS) * time.Millisecond)
						}
						st := map[string]any{
							"time":  time.Now().Format(time.RFC3339Nano),
							"level": "notice",
							"msg":   "Transferred",
							"stats": map[string]any{
								"bytes": int64(i) * rule.Stats.BytesStep,
							},
						}
						if b, err := json.Marshal(st); err == nil {
							_, _ = f.Write(append(b, '\n'))
						}
					}
				}
				_ = f.Close()
			}
		}
	}

	for _, wf := range rule.WriteFiles {
		_ = os.MkdirAll(filepath.Dir(wf.Path), 0o750)
		_ = os.WriteFile(wf.Path, []byte(wf.Body), 0o644)
	}
	for _, df := range rule.DeleteFiles {
		_ = os.Remove(df)
	}

	if rule.Hang {
		for {
			time.Sleep(time.Minute)
		}
	}
	os.Exit(rule.Exit)
}

func findFlagValue(args []string, flag string) string {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func recordCall(callsPath string, args []string) {
	var names []string
	for _, e := range os.Environ() {
		if idx := strings.IndexByte(e, '='); idx > 0 {
			names = append(names, e[:idx])
		}
	}
	b, err := json.Marshal(callRecord{Argv: args, EnvNames: names})
	if err != nil {
		return
	}
	f, err := os.OpenFile(callsPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = f.Write(append(b, '\n'))
	_ = f.Close()
}

func loadCounts(path string) map[int]int {
	out := make(map[int]int)
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func saveCounts(path string, m map[int]int) {
	if b, err := json.Marshal(m); err == nil {
		_ = os.WriteFile(path, b, 0o644)
	}
}
