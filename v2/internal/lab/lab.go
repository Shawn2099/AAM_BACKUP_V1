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
	offset   time.Duration
	readAt   time.Time // real time of the last read attempt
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

// offsetReread bounds how often the offset file is read: at most once per 100 ms of real time, so a busy
// logger cannot keep the file open and block the harness's rename.
const offsetReread = 100 * time.Millisecond

// offsetLimit is the largest offset accepted either way (two hundred years, as internal/sim/labfile).
const offsetLimit = 200 * 365 * 24 * time.Hour

// Now is the lab clock: the real clock plus the offset file's value. A missing or unreadable file is a
// fault (see SetFaultHandler): before the first good read the offset is 0, as the contract says; after a
// good read the last good offset is kept, so a read that races the harness's rename cannot throw the
// program's date back by months for one call. A failed read is retried twice, 5 ms apart.
func (s *Settings) Now() time.Time {
	rt := time.Now()
	return rt.Add(s.currentOffset(rt))
}

func (s *Settings) currentOffset(rt time.Time) time.Duration {
	s.mu.Lock()
	if s.everRead && !s.readAt.IsZero() && !rt.Before(s.readAt) && rt.Sub(s.readAt) < offsetReread {
		d := s.offset
		s.mu.Unlock()
		return d
	}
	s.readAt = rt
	var d time.Duration
	var err error
	for i := 0; i < 3; i++ {
		if i > 0 {
			time.Sleep(5 * time.Millisecond)
		}
		if d, err = ReadOffset(s.ClockOffsetFile); err == nil {
			break
		}
	}
	var notify func(error)
	var report error
	if err == nil {
		s.offset, s.everRead = d, true
		if s.faultErr != nil {
			s.faultErr, notify = nil, s.onFault
		}
	} else {
		if s.faultErr == nil || s.faultErr.Error() != err.Error() {
			notify, report = s.onFault, err
		}
		s.faultErr = err
	}
	out := s.offset
	s.mu.Unlock()
	if notify != nil {
		// Never called with the lock held, and asynchronously: the handler logs, and the logger reads this clock.
		go notify(report)
	}
	return out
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

// ReadOffset reads the clock offset file: one integer, the lab date offset in whole seconds, ASCII decimal
// with an optional sign and a trailing newline (internal/sim/labfile WriteOffset).
func ReadOffset(path string) (time.Duration, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return ParseOffset(b)
}

// ParseOffset parses offset file contents.
func ParseOffset(b []byte) (time.Duration, error) {
	v := strings.TrimSpace(string(b))
	if v == "" {
		return 0, errors.New("lab: empty clock offset file")
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("lab: clock offset %q is not an integer number of seconds", v)
	}
	if n > int64(offsetLimit/time.Second) || n < -int64(offsetLimit/time.Second) {
		return 0, fmt.Errorf("lab: clock offset %d s is out of range", n)
	}
	return time.Duration(n) * time.Second, nil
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
