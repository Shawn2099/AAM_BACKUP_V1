//go:build sim

// Package nasoff is the protocol between the shutdown stand-in (cmd/aamsim-nasoff, which a lab build
// starts in place of shutdown.exe with the same arguments) and the NAS actor.
//
// Folder layout (<lane>\nasoff):
//
//	mode.json        written by the NAS actor: what the stand-in answers (accepted, refused, stay_on)
//	calls.jsonl      appended by the stand-in: every call with its exact arguments and exit code
//	signal\*.json    one file per call; the NAS actor picks it up, acts, and deletes it
//
// The stand-in finds the folder from aamsim-nasoff.json beside its executable.
package nasoff

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Modes.
const (
	Accepted = "accepted" // exit 0; the NAS powers off after the /t delay
	Refused  = "refused"  // exit Mode.Exit (default 5, ERROR_ACCESS_DENIED, what shutdown.exe returns when the remote machine refuses); NAS stays on
	StayOn   = "stay_on"  // exit 0, but the NAS stays on
)

// DefaultRefusal is the refusal exit code.
const DefaultRefusal = 5

// Mode is mode.json.
type Mode struct {
	Mode string `json:"mode"`
	Exit int    `json:"exit,omitempty"`
}

// Config is aamsim-nasoff.json beside the executable.
type Config struct {
	Dir  string `json:"dir"`
	Lane string `json:"lane"`
}

// ConfigName is the config file name.
const ConfigName = "aamsim-nasoff.json"

// Call is one invocation.
type Call struct {
	Real time.Time `json:"real"`
	Args []string  `json:"args"`
	Mode string    `json:"mode"`
	Exit int       `json:"exit"`
	PID  int       `json:"pid"`
	PPID int       `json:"ppid"`
}

// Parsed is what the arguments say.
type Parsed struct {
	Host     string        // \\host of /m
	Shutdown bool          // /s
	Delay    time.Duration // /t
	Force    bool          // /f
	Comment  string        // /c
	Abort    bool          // /a
}

// Parse reads shutdown.exe arguments (/m \\host /s /t 60 /f /c "comment"; "-" works like "/").
func Parse(args []string) (Parsed, error) {
	var p Parsed
	for i := 0; i < len(args); i++ {
		a := strings.ToLower(args[i])
		if len(a) < 2 || (a[0] != '/' && a[0] != '-') {
			return p, fmt.Errorf("unexpected argument %q", args[i])
		}
		switch a[1:] {
		case "m":
			if i+1 >= len(args) {
				return p, fmt.Errorf("/m needs a host")
			}
			i++
			p.Host = strings.TrimPrefix(args[i], `\\`)
		case "s":
			p.Shutdown = true
		case "a":
			p.Abort = true
		case "f":
			p.Force = true
		case "t":
			if i+1 >= len(args) {
				return p, fmt.Errorf("/t needs seconds")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 0 || n > 315360000 {
				return p, fmt.Errorf("/t %q", args[i])
			}
			p.Delay = time.Duration(n) * time.Second
		case "c":
			if i+1 >= len(args) {
				return p, fmt.Errorf("/c needs a comment")
			}
			i++
			p.Comment = args[i]
		default:
			return p, fmt.Errorf("unknown switch %q", args[i])
		}
	}
	if !p.Shutdown && !p.Abort {
		return p, fmt.Errorf("neither /s nor /a")
	}
	if p.Host == "" {
		return p, fmt.Errorf("no /m host: the stand-in never acts on this machine")
	}
	return p, nil
}

// ReadMode reads mode.json; missing means accepted.
func ReadMode(dir string) Mode {
	b, err := os.ReadFile(filepath.Join(dir, "mode.json"))
	if err != nil {
		return Mode{Mode: Accepted}
	}
	var m Mode
	if json.Unmarshal(b, &m) != nil || m.Mode == "" {
		return Mode{Mode: Accepted}
	}
	if m.Mode == Refused && m.Exit == 0 {
		m.Exit = DefaultRefusal
	}
	return m
}

// WriteMode writes mode.json (rename over the old one).
func WriteMode(dir string, m Mode) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, _ := json.Marshal(m)
	tmp := filepath.Join(dir, "mode.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "mode.json"))
}

// Record appends the call to calls.jsonl and drops a signal file.
func Record(dir string, c Call) error {
	if err := os.MkdirAll(filepath.Join(dir, "signal"), 0o755); err != nil {
		return err
	}
	b, _ := json.Marshal(c)
	f, err := os.OpenFile(filepath.Join(dir, "calls.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(b, '\n'))
	serr := f.Sync()
	f.Close()
	if werr != nil || serr != nil {
		return fmt.Errorf("calls.jsonl: %v %v", werr, serr)
	}
	name := filepath.Join(dir, "signal", fmt.Sprintf("%d-%d.json", c.Real.UnixNano(), c.PID))
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// TakeSignals returns and removes pending signal files, oldest first.
func TakeSignals(dir string) ([]Call, error) {
	sd := filepath.Join(dir, "signal")
	es, err := os.ReadDir(sd)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range es {
		if strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var out []Call
	for _, n := range names {
		p := filepath.Join(sd, n)
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var c Call
		if json.Unmarshal(b, &c) == nil {
			out = append(out, c)
		}
		_ = os.Remove(p)
	}
	return out, nil
}

// ReadCalls reads calls.jsonl.
func ReadCalls(dir string) ([]Call, error) {
	b, err := os.ReadFile(filepath.Join(dir, "calls.jsonl"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Call
	for _, ln := range strings.Split(string(b), "\n") {
		var c Call
		if json.Unmarshal([]byte(ln), &c) == nil {
			out = append(out, c)
		}
	}
	return out, nil
}
