// Package lab is the product side of the lab settings contract (docs/HARNESS.md section 1, "The lab
// settings contract"). The harness writes one flat file per lane (internal/sim/labfile); a lab build (build
// tag testseams) reads it once per process and the composition root (app, cli, setup; config for its address rule) applies it.
//
// Only the files with the testseams build constraint know the environment variable that names the file or
// read the file. In a release build Current always returns (nil, nil): nothing here can become active, and
// every caller's lab branch is dead code. lab_release_test.go proves it on the sources and on the binary.
//
// The package imports only the standard library (layer L1, internal/paths/imports_test.go).
package lab

import (
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Settings are the 13 keys of the contract, plus what the loader derived from them. The harness never
// rewrites the file after install, so it is read once per process; only the clock offset file is live.
type Settings struct {
	Lane            string
	ServiceName     string
	TaskName        string
	Home            string
	DashboardPort   int
	ClockOffsetFile string
	NettimeURL      string
	NettimeCA       string
	NASLocalOK      bool
	ShutdownExe     string
	WakeAddr        string
	CloudRoot       string
	MailCA          string

	// File is the lab file's absolute path. EnvLine ("NAME=path") is what the service environment
	// carries, and TaskArgs is what the watchdog task passes before its verb (a task has no environment).
	// The loader fills all three; nothing else in the product spells the variable's name.
	File     string
	EnvLine  string
	TaskArgs []string

	nettimeRoots *x509.CertPool
	mailRoots    *x509.CertPool

	mu       sync.Mutex
	offset   time.Duration // program offset: the date the program sees = real clock + offset
	trueOff  time.Duration // true lab offset (program offset without the scenario's clock skew); valid when hasTrue
	hasTrue  bool          // the last good read carried a true offset (two-number file)
	readAt   time.Time     // real time of the last read attempt
	everRead bool
	faultErr error
	onFault  func(error)
}

var (
	// loadHook and argsHook are set by load_testseams.go. Nil in a release build.
	loadHook func() (*Settings, error)
	argsHook func(args []string) []string

	once   sync.Once
	cur    *Settings
	curErr error
)

// Current returns the lab settings of this process: (nil, nil) when no lab file is named (always, in a
// release build), the settings when the file is named and valid, and an error when it is named but
// unreadable or fails its checks. The caller must then refuse to start: there is no fallback to
// production names or folders.
func Current() (*Settings, error) {
	once.Do(func() {
		if loadHook != nil {
			cur, curErr = loadHook()
			if curErr != nil {
				cur = nil
				curErr = fmt.Errorf("LAB BUILD: refusing to start: %w", curErr)
			}
		}
	})
	return cur, curErr
}

// Active returns the settings, or nil when no lab file is active. Callers that may run before the process
// refused on a bad file must use Current.
func Active() *Settings {
	s, err := Current()
	if err != nil {
		return nil
	}
	return s
}

// StripArgs removes the lab build's leading "--lab-file <path>" from a command line (argv[0] first) and
// names the file for this process. It is how the watchdog task, which cannot carry an environment, reaches
// the lab file. A release build returns args unchanged, so the flag is an unknown command there.
func StripArgs(args []string) []string {
	if argsHook == nil {
		return args
	}
	return argsHook(args)
}

// Banner is the text written at every log start and on the dashboard: "LAB BUILD lane <lane>".
func (s *Settings) Banner() string { return "LAB BUILD lane " + s.Lane }

// NowFunc returns the program clock: time.Now outside a lab, the lab clock (real time plus the offset in
// the clock offset file) in a lab.
func NowFunc() func() time.Time {
	if s := Active(); s != nil {
		return s.Now
	}
	return time.Now
}

// MonoFunc returns the program's running-time clock (a monotonic reading since the call), the partner of
// NowFunc. Outside a lab (always, in a release build) it is the plain process clock. In a lab it is the real
// running time plus the change in the TRUE lab offset since the call (H2, docs/HARNESS.md section 1): a
// time-lapse skip of N lab hours advances it by N hours, as a machine would have run them, while a scenario
// clock event (jump, drift, cmos, fix) changes only the program offset, so Now moves and Mono does not,
// which is how a wrong clock looks on a real machine.
func MonoFunc() func() time.Duration {
	if s := Active(); s != nil {
		return s.MonoFunc()
	}
	start := time.Now()
	return func() time.Duration { return time.Since(start) }
}

// MonoFunc is the lab running-time clock of s (see the package function MonoFunc). The base true offset is
// taken at the first good read that carries one, so a file missing at the start cannot make Mono jump by
// the whole lab offset later. A one-number (older) offset file has no true offset: Mono is then plain real
// time, the earlier meaning, and every skip looks like a clock jump. Mono never goes backwards: the end of a
// hold moves the true offset back by the hold's real length (the service was suspended meanwhile), which
// nets to zero, but whole-second truncation can leave a sub-second step back.
func (s *Settings) MonoFunc() func() time.Duration {
	start := time.Now()
	var mu sync.Mutex
	var base, last time.Duration
	var haveBase bool
	return func() time.Duration {
		rt := time.Now()
		_, tr, ok := s.offsets(rt)
		mu.Lock()
		defer mu.Unlock()
		d := rt.Sub(start) // Go's monotonic reading: immune to wall clock steps
		if ok {
			if !haveBase {
				base, haveBase = tr, true
			}
			d += tr - base
		}
		if d < last {
			d = last
		}
		last = d
		return d
	}
}

// offsetReread bounds how often the offset file is read: at most once per 100 ms of real time, so a busy
// logger cannot keep the file open and block the harness's rename.
const offsetReread = 100 * time.Millisecond

// offsetLimit is the largest offset accepted either way (two hundred years, as internal/sim/labfile).
const offsetLimit = 200 * 365 * 24 * time.Hour

// Now is the lab clock: the real clock plus the offset file's program offset. A missing or unreadable file
// is a fault (see SetFaultHandler): before the first good read the offset is 0, as the contract says; after a
// good read the last good offsets are kept, so a read that races the harness's rename cannot throw the
// program's date back by months for one call. A failed read is retried twice, 5 ms apart.
func (s *Settings) Now() time.Time {
	rt := time.Now()
	prog, _, _ := s.offsets(rt)
	return rt.Add(prog)
}

// offsets returns the program offset and, when the file carries one, the true offset, both from the same
// read of the file and cached together. Two separate reads (or files) would give a false drift whenever a
// skip landed between them.
func (s *Settings) offsets(rt time.Time) (prog, trueOff time.Duration, hasTrue bool) {
	s.mu.Lock()
	if s.everRead && !s.readAt.IsZero() && !rt.Before(s.readAt) && rt.Sub(s.readAt) < offsetReread {
		p, t, h := s.offset, s.trueOff, s.hasTrue
		s.mu.Unlock()
		return p, t, h
	}
	s.readAt = rt
	var o Offsets
	var err error
	for i := 0; i < 3; i++ {
		if i > 0 {
			time.Sleep(5 * time.Millisecond)
		}
		if o, err = ReadOffsets(s.ClockOffsetFile); err == nil {
			break
		}
	}
	var notify func(error)
	var report error
	if err == nil {
		s.offset, s.trueOff, s.hasTrue, s.everRead = o.Program, o.True, o.HasTrue, true
		if s.faultErr != nil {
			s.faultErr, notify = nil, s.onFault
		}
	} else {
		if s.faultErr == nil || s.faultErr.Error() != err.Error() {
			notify, report = s.onFault, err
		}
		s.faultErr = err
	}
	p, t, h := s.offset, s.trueOff, s.hasTrue
	s.mu.Unlock()
	if notify != nil {
		// Never called with the lock held, and asynchronously: the handler logs, and the logger reads this clock.
		go notify(report)
	}
	return p, t, h
}

// SetFaultHandler sets the function told about clock offset faults: a non-nil error when the file became
// unreadable or malformed, nil when it was read again. It is called on changes only, never with a lock held.
func (s *Settings) SetFaultHandler(f func(error)) {
	s.mu.Lock()
	s.onFault = f
	err := s.faultErr
	s.mu.Unlock()
	if err != nil && f != nil {
		go f(err)
	}
}

// ClockFault returns the current offset file fault, or nil.
func (s *Settings) ClockFault() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.faultErr
}

// Offsets is the content of the clock offset file.
type Offsets struct {
	Program time.Duration // the date the program sees = real clock + Program
	True    time.Duration // the true lab date = real clock + True (valid when HasTrue)
	HasTrue bool          // false for the older one-number file
}

// ReadOffset reads the clock offset file and returns the program offset (see ParseOffsets).
func ReadOffset(path string) (time.Duration, error) {
	o, err := ReadOffsets(path)
	return o.Program, err
}

// ReadOffsets reads the clock offset file (see ParseOffsets).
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

// ParseOffsets parses offset file contents (internal/sim/labfile WriteOffsets): one line of one or two
// integers in whole seconds, ASCII decimal with an optional sign, separated by a blank, and a trailing
// newline. The first is the program offset, the second the true lab offset, for example "2595600 2592000\n".
// The older one-number form ("2592000\n") is still read; it has no true offset.
func ParseOffsets(b []byte) (Offsets, error) {
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return Offsets{}, errors.New("lab: empty clock offset file")
	}
	if len(f) > 2 {
		return Offsets{}, fmt.Errorf("lab: clock offset file %q holds more than two numbers", strings.TrimSpace(string(b)))
	}
	var o Offsets
	for i, v := range f {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return Offsets{}, fmt.Errorf("lab: clock offset %q is not an integer number of seconds", v)
		}
		if n > int64(offsetLimit/time.Second) || n < -int64(offsetLimit/time.Second) {
			return Offsets{}, fmt.Errorf("lab: clock offset %d s is out of range", n)
		}
		if i == 0 {
			o.Program = time.Duration(n) * time.Second
		} else {
			o.True, o.HasTrue = time.Duration(n)*time.Second, true
		}
	}
	return o, nil
}

// NettimeRoots is the pool the internet time server is checked against (nil when nettime_url is empty).
func (s *Settings) NettimeRoots() *x509.CertPool { return s.nettimeRoots }

// MailRoots is the pool the mail server is checked against (nil when mail_ca is empty: system roots).
func (s *Settings) MailRoots() *x509.CertPool { return s.mailRoots }

// Listen returns listen with its port replaced by the lab dashboard port. The host part is kept
// (0.0.0.0 when listen has none or cannot be parsed).
func (s *Settings) Listen(listen string) string {
	host, _, err := net.SplitHostPort(listen)
	if err != nil || host == "" {
		host = "0.0.0.0"
	}
	return net.JoinHostPort(host, strconv.Itoa(s.DashboardPort))
}

// FirewallRule is the lab dashboard's firewall rule name (never the production "AAM Backup Dashboard").
func (s *Settings) FirewallRule() string { return "AAM Lab Dashboard " + s.ServiceName }

// labTestNet is TEST-NET-1 (RFC 5737), the range the harness puts the NAS stand-in in, on the loopback
// interface. No real machine ever has such an address.
var labTestNet = &net.IPNet{IP: net.IPv4(192, 0, 2, 0).To4(), Mask: net.CIDRMask(24, 32)}

// IsLabNASAddr reports whether ip is in TEST-NET-1, the only range a lab NAS on this machine may use.
func IsLabNASAddr(ip net.IP) bool { return ip != nil && labTestNet.Contains(ip) }

// CheckPath refuses a path that is production's: C:\AAMBackup or %ProgramData%\AAM (and anything below).
// An empty path passes. what names the setting in the error.
func CheckPath(what, p string) error {
	if strings.TrimSpace(p) == "" {
		return nil
	}
	low := strings.ToLower(filepath.Clean(p))
	if low == `c:\aambackup` || strings.HasPrefix(low, `c:\aambackup\`) {
		return fmt.Errorf("%s %q is the production folder C:\\AAMBackup", what, p)
	}
	if pd := os.Getenv("ProgramData"); pd != "" {
		prod := strings.ToLower(filepath.Join(pd, "AAM"))
		if low == prod || strings.HasPrefix(low, prod+`\`) {
			return fmt.Errorf("%s %q is the production data folder %s", what, p, filepath.Join(pd, "AAM"))
		}
	}
	if strings.Contains(low, `\programdata\aam\`) || strings.HasSuffix(low, `\programdata\aam`) {
		return fmt.Errorf("%s %q is a production data folder", what, p)
	}
	return nil
}
