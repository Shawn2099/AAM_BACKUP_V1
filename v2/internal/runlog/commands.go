package runlog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aam/internal/buildinfo"
)

// RedactMinLen is the minimum secret length for substring redaction in argv.
const RedactMinLen = 8

var cmdMu sync.Mutex

// Command records one external tool invocation in commands.jsonl.
type Command struct {
	Time       time.Time
	Step       string
	Argv       []string
	Env        []string
	Exit       int
	SpawnError string
	Killed     string
	LimitS     int64
	DurationMS int64
}

type commandLine struct {
	Time       string   `json:"time"`
	Step       string   `json:"step"`
	Argv       []string `json:"argv"`
	Env        []string `json:"env"`
	Exit       int      `json:"exit"`
	SpawnError string   `json:"spawn_error"`
	Killed     string   `json:"killed"`
	LimitS     int64    `json:"limit_s"`
	DurationMS int64    `json:"duration_ms"`
}

// AppendCommand appends one redacted command record to commands.jsonl.
func AppendCommand(d Dir, c Command, secrets []string) error {
	redactedArgv := make([]string, len(c.Argv))
	for i, arg := range c.Argv {
		redactedArgv[i] = redactArg(arg, secrets)
	}

	envNames := make([]string, len(c.Env))
	for i, e := range c.Env {
		if idx := strings.IndexByte(e, '='); idx >= 0 {
			envNames[i] = e[:idx]
		} else {
			envNames[i] = e
		}
	}

	rec := commandLine{
		Time:       buildinfo.TS(c.Time),
		Step:       c.Step,
		Argv:       redactedArgv,
		Env:        envNames,
		Exit:       c.Exit,
		SpawnError: c.SpawnError,
		Killed:     c.Killed,
		LimitS:     c.LimitS,
		DurationMS: c.DurationMS,
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	b = append(b, '\n')

	cmdMu.Lock()
	defer cmdMu.Unlock()

	f, err := os.OpenFile(filepath.Join(d.Path, "commands.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(b)
	return err
}

func redactArg(arg string, secrets []string) string {
	for _, s := range secrets {
		if s == "" {
			continue
		}
		if arg == s || (len(s) >= RedactMinLen && strings.Contains(arg, s)) {
			return "<redacted>"
		}
	}
	return arg
}
