//go:build sim

// Package labfile writes the lab settings file of one lane exactly as "The lab settings contract" of
// docs/HARNESS.md section 1 gives it, and the clock offset file it names, and checks the safety pairings
// of "Lab build safety" before anything is installed.
//
// The file is flat TOML (key = value, no tables). It is rendered by hand here because the import rules
// (internal/paths, PTH-006) allow the TOML library only in the product's config package and in
// sim/scenario/load.go; the tests parse the output back with the library to prove it is valid TOML.
package labfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Settings are the keys of the lab settings contract (HARNESS.md section 1), one file per lane.
type Settings struct {
	Lane            string `toml:"lane"`
	ServiceName     string `toml:"service_name"`
	TaskName        string `toml:"task_name"`
	Home            string `toml:"home"`
	DashboardPort   int    `toml:"dashboard_port"`
	ClockOffsetFile string `toml:"clock_offset_file"`
	NettimeURL      string `toml:"nettime_url"`
	NettimeCA       string `toml:"nettime_ca"`
	NASLocalOK      bool   `toml:"nas_local_ok"`
	ShutdownExe     string `toml:"shutdown_exe"`
	WakeAddr        string `toml:"wake_addr"`
	CloudRoot       string `toml:"cloud_root"`
	MailCA          string `toml:"mail_ca"`
}

// Keys lists the contract's keys in the order they are written. Every key is always written, empty or
// not, so the lab build can tell "named but empty" from "missing" (the contract: incomplete = refuse).
var Keys = []string{
	"lane", "service_name", "task_name", "home", "dashboard_port", "clock_offset_file",
	"nettime_url", "nettime_ca", "nas_local_ok", "shutdown_exe", "wake_addr", "cloud_root", "mail_ca",
}

// EnvVar is the environment variable that names the file on the lab service and the lab watchdog task.
const EnvVar = "AAM_LAB_FILE"

// Render returns the file contents: a comment header and one line per key, in Keys order.
func (s Settings) Render() []byte {
	var b strings.Builder
	b.WriteString("# AAM Backup lab settings (docs/HARNESS.md, \"The lab settings contract\").\n")
	b.WriteString("# Written by aamsim for lane " + s.Lane + ". Read only by a lab build (tag testseams) through " + EnvVar + ".\n")
	b.WriteString("# After install the harness never rewrites this file; it moves the lab date through clock_offset_file only.\n")
	for _, k := range Keys {
		b.WriteString(k)
		b.WriteString(" = ")
		b.WriteString(s.value(k))
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func (s Settings) value(k string) string {
	switch k {
	case "lane":
		return quote(s.Lane)
	case "service_name":
		return quote(s.ServiceName)
	case "task_name":
		return quote(s.TaskName)
	case "home":
		return quote(s.Home)
	case "dashboard_port":
		return strconv.Itoa(s.DashboardPort)
	case "clock_offset_file":
		return quote(s.ClockOffsetFile)
	case "nettime_url":
		return quote(s.NettimeURL)
	case "nettime_ca":
		return quote(s.NettimeCA)
	case "nas_local_ok":
		return strconv.FormatBool(s.NASLocalOK)
	case "shutdown_exe":
		return quote(s.ShutdownExe)
	case "wake_addr":
		return quote(s.WakeAddr)
	case "cloud_root":
		return quote(s.CloudRoot)
	case "mail_ca":
		return quote(s.MailCA)
	}
	panic("labfile: unknown key " + k)
}

// quote renders a TOML basic string. Windows paths are written with escaped backslashes.
func quote(v string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range v {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Write writes the file atomically (temporary file in the same folder, then rename).
func (s Settings) Write(path string) error {
	if !utf8.ValidString(s.Home + s.ClockOffsetFile + s.ShutdownExe + s.CloudRoot) {
		return errors.New("labfile: paths must be valid UTF-8")
	}
	return WriteAtomic(path, s.Render())
}

// WriteAtomic writes b to path through a temporary file and a rename, retrying the rename for a few
// seconds when a reader holds the target open (Windows refuses to replace a file that is open without
// FILE_SHARE_DELETE).
func WriteAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	tn := tmp.Name()
	_, werr := tmp.Write(b)
	serr := tmp.Sync()
	cerr := tmp.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = os.Remove(tn)
		return err
	}
	var rerr error
	for i := 0; i < 50; i++ {
		if rerr = os.Rename(tn, path); rerr == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = os.Remove(tn)
	return fmt.Errorf("labfile: replace %s: %w", path, rerr)
}

// ---------- the clock offset file ----------

// The offset file holds one line of two integers in whole seconds, ASCII decimal with an optional sign,
// separated by one blank, and a trailing newline, for example "2595600 2592000\n":
//
//   - the program offset: the date the program sees = real clock + program offset (true offset + the
//     scenario's clock skew);
//   - the true offset: the true lab date = real clock + true offset. The lab build's running-time clock
//     (lab.MonoFunc) follows its changes, so a time-lapse skip is not a clock jump while a clock event is
//     (H2, docs/HARNESS.md section 1).
//
// Both are in one file, written by one rename and read in one read, so a reader never pairs a program
// offset with a true offset from another write. The older one-number form ("2592000\n", program offset
// only) is still read; a lab build then counts running time in real time (every skip looks like a clock
// jump). The harness replaces the file atomically; a reader reads the whole file on every use.

// WriteOffsets writes the offset file atomically. Both offsets are truncated to whole seconds.
func WriteOffsets(path string, prog, trueOff time.Duration) error {
	line := strconv.FormatInt(int64(prog/time.Second), 10) + " " + strconv.FormatInt(int64(trueOff/time.Second), 10) + "\n"
	return WriteAtomic(path, []byte(line))
}

// Offsets is the content of the offset file.
type Offsets struct {
	Program time.Duration
	True    time.Duration // valid when HasTrue
	HasTrue bool          // false for the older one-number file
}

// ReadOffset reads the offset file and returns the program offset. It returns an error for a missing,
// empty or malformed file (the lab build then uses offset 0 and logs a fault; the harness treats it as an
// error).
func ReadOffset(path string) (time.Duration, error) {
	o, err := ReadOffsets(path)
	return o.Program, err
}

// ReadOffsets reads both offsets of the offset file.
func ReadOffsets(path string) (Offsets, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Offsets{}, err
	}
	return ParseOffsets(b)
}

// ParseOffset parses offset file contents and returns the program offset.
func ParseOffset(b []byte) (time.Duration, error) {
	o, err := ParseOffsets(b)
	return o.Program, err
}

// ParseOffsets parses offset file contents: one or two integers (see above).
func ParseOffsets(b []byte) (Offsets, error) {
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return Offsets{}, errors.New("labfile: empty offset file")
	}
	if len(f) > 2 {
		return Offsets{}, fmt.Errorf("labfile: offset file %q holds more than two numbers", strings.TrimSpace(string(b)))
	}
	const limit = 200 * 365 * 24 * 3600 // two hundred years either way
	var o Offsets
	for i, s := range f {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return Offsets{}, fmt.Errorf("labfile: offset %q is not an integer number of seconds", s)
		}
		if n > limit || n < -limit {
			return Offsets{}, fmt.Errorf("labfile: offset %d s is out of range", n)
		}
		if i == 0 {
			o.Program = time.Duration(n) * time.Second
		} else {
			o.True, o.HasTrue = time.Duration(n)*time.Second, true
		}
	}
	return o, nil
}

// ---------- reading back (for tests and for `aamsim cleanup`, which must work after a crash) ----------

// ParseFlat reads a flat key = value file written by Render. It understands exactly what Render writes:
// comments, basic strings, integers and booleans.
func ParseFlat(b []byte) (map[string]string, error) {
	out := map[string]string{}
	for i, ln := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		k, v, ok := strings.Cut(ln, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: no '='", i+1)
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if strings.HasPrefix(v, `"`) {
			u, err := strconv.Unquote(v)
			if err != nil {
				return nil, fmt.Errorf("line %d: %v", i+1, err)
			}
			v = u
		}
		out[k] = v
	}
	return out, nil
}

// Load reads a lab settings file written by Write.
func Load(path string) (Settings, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Settings{}, err
	}
	m, err := ParseFlat(b)
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", path, err)
	}
	var missing []string
	for _, k := range Keys {
		if _, ok := m[k]; !ok {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return Settings{}, fmt.Errorf("%s: incomplete, missing %s", path, strings.Join(missing, ", "))
	}
	port, err := strconv.Atoi(m["dashboard_port"])
	if err != nil {
		return Settings{}, fmt.Errorf("%s: dashboard_port: %v", path, err)
	}
	ok, err := strconv.ParseBool(m["nas_local_ok"])
	if err != nil {
		return Settings{}, fmt.Errorf("%s: nas_local_ok: %v", path, err)
	}
	return Settings{
		Lane: m["lane"], ServiceName: m["service_name"], TaskName: m["task_name"], Home: m["home"],
		DashboardPort: port, ClockOffsetFile: m["clock_offset_file"], NettimeURL: m["nettime_url"],
		NettimeCA: m["nettime_ca"], NASLocalOK: ok, ShutdownExe: m["shutdown_exe"], WakeAddr: m["wake_addr"],
		CloudRoot: m["cloud_root"], MailCA: m["mail_ca"],
	}, nil
}
