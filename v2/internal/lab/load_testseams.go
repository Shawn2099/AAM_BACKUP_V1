//go:build testseams

package lab

// This file is the only product code that knows the lab file's environment variable or reads the file.
// It is compiled into lab builds (tag testseams) only; lab_release_test.go proves a release build has
// neither the name nor this code.

import (
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// EnvVar names the lab file on the lab service and in the lab harness (internal/sim/labfile.EnvVar).
const EnvVar = "AAM_LAB_FILE"

// ArgFlag is the leading command-line form of EnvVar, for the watchdog task (a task has no environment).
const ArgFlag = "--lab-file"

// Keys are the contract's keys (internal/sim/labfile.Keys). Every key must be present; no other key may be.
var Keys = []string{
	"lane", "service_name", "task_name", "home", "dashboard_port", "clock_offset_file",
	"nettime_url", "nettime_ca", "nas_local_ok", "shutdown_exe", "wake_addr", "cloud_root", "mail_ca",
}

func init() {
	loadHook = func() (*Settings, error) {
		p := os.Getenv(EnvVar)
		if p == "" {
			return nil, nil
		}
		return Load(p)
	}
	argsHook = func(args []string) []string {
		if len(args) >= 3 && args[1] == ArgFlag {
			_ = os.Setenv(EnvVar, args[2])
			return append([]string{args[0]}, args[3:]...)
		}
		return args
	}
}

// Load reads and checks a lab file. Any failure is an error: the caller refuses to start.
func Load(path string) (*Settings, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("%s %q is not an absolute path", EnvVar, path)
	}
	if strings.ContainsAny(path, " \t\"") {
		// The watchdog task's command line carries the path unquoted (winsys.TaskSpec joins with spaces).
		return nil, fmt.Errorf("%s %q may not contain spaces or quotes", EnvVar, path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("lab file %s: %w", path, err)
	}
	m, err := parseFlat(b)
	if err != nil {
		return nil, fmt.Errorf("lab file %s: %w", path, err)
	}
	var missing, unknown []string
	known := map[string]bool{}
	for _, k := range Keys {
		known[k] = true
		if _, ok := m[k]; !ok {
			missing = append(missing, k)
		}
	}
	for k := range m {
		if !known[k] {
			unknown = append(unknown, k)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("lab file %s is incomplete: missing %s", path, strings.Join(missing, ", "))
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("lab file %s has unknown keys: %s", path, strings.Join(unknown, ", "))
	}
	port, err := strconv.Atoi(m["dashboard_port"])
	if err != nil {
		return nil, fmt.Errorf("lab file %s: dashboard_port: %v", path, err)
	}
	localOK, err := strconv.ParseBool(m["nas_local_ok"])
	if err != nil {
		return nil, fmt.Errorf("lab file %s: nas_local_ok: %v", path, err)
	}
	s := &Settings{
		Lane: m["lane"], ServiceName: m["service_name"], TaskName: m["task_name"], Home: m["home"],
		DashboardPort: port, ClockOffsetFile: m["clock_offset_file"], NettimeURL: m["nettime_url"],
		NettimeCA: m["nettime_ca"], NASLocalOK: localOK, ShutdownExe: m["shutdown_exe"], WakeAddr: m["wake_addr"],
		CloudRoot: m["cloud_root"], MailCA: m["mail_ca"],
		File: path, EnvLine: EnvVar + "=" + path, TaskArgs: []string{ArgFlag, path},
	}
	if err := check(s); err != nil {
		return nil, fmt.Errorf("lab file %s refused:\n  %w", path, err)
	}
	if s.NettimeCA != "" {
		if s.nettimeRoots, err = loadPool(s.NettimeCA); err != nil {
			return nil, fmt.Errorf("lab file %s: nettime_ca: %w", path, err)
		}
	}
	if s.MailCA != "" {
		if s.mailRoots, err = loadPool(s.MailCA); err != nil {
			return nil, fmt.Errorf("lab file %s: mail_ca: %w", path, err)
		}
	}
	return s, nil
}

// check applies the settings-only rules of internal/sim/labfile.CheckSafety, which the harness also runs
// before install, so a file the harness would refuse is refused here too.
func check(s *Settings) error {
	var errs []string
	add := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }
	for _, kv := range [][2]string{{"lane", s.Lane}, {"service_name", s.ServiceName}, {"task_name", s.TaskName}, {"home", s.Home}, {"clock_offset_file", s.ClockOffsetFile}} {
		if strings.TrimSpace(kv[1]) == "" {
			add("%s is empty", kv[0])
		}
	}
	if s.DashboardPort <= 0 || s.DashboardPort > 65535 {
		add("dashboard_port %d is not a port", s.DashboardPort)
	} else if s.DashboardPort == 8443 {
		add("dashboard_port 8443 is the production port")
	}
	if s.NASLocalOK && strings.TrimSpace(s.ShutdownExe) == "" {
		add("nas_local_ok is set but shutdown_exe is empty: the real shutdown.exe could be aimed at this machine")
	}
	if s.ShutdownExe != "" && strings.EqualFold(filepath.Base(s.ShutdownExe), "shutdown.exe") {
		add("shutdown_exe %q is the real shutdown.exe", s.ShutdownExe)
	}
	for _, kv := range [][2]string{{"service_name", s.ServiceName}, {"task_name", s.TaskName}} {
		if strings.EqualFold(kv[1], "AamBackup") || strings.Contains(strings.ToLower(kv[1]), `\aam\`) {
			add("%s %q is a production name", kv[0], kv[1])
		}
		if kv[1] != "" && !strings.HasPrefix(strings.ToLower(kv[1]), "aamlab") {
			add("%s %q must start with AamLab", kv[0], kv[1])
		}
		if strings.ContainsAny(kv[1], ` \/"`) {
			add("%s %q may not contain spaces, slashes or quotes", kv[0], kv[1])
		}
	}
	if s.Home != "" {
		h := strings.ToLower(filepath.Clean(s.Home))
		if !hasSegment(h, "aam_sim") && !hasSegment(h, "aam_lab") {
			add("home %q is not inside an aam_sim or aam_lab folder", s.Home)
		}
	}
	for _, kv := range [][2]string{{"home", s.Home}, {"clock_offset_file", s.ClockOffsetFile}, {"shutdown_exe", s.ShutdownExe}, {"cloud_root", s.CloudRoot}, {"nettime_ca", s.NettimeCA}, {"mail_ca", s.MailCA}} {
		if kv[1] == "" {
			continue
		}
		if !filepath.IsAbs(kv[1]) {
			add("%s %q is not an absolute path", kv[0], kv[1])
		}
		if err := CheckPath(kv[0], kv[1]); err != nil {
			add("%v", err)
		}
	}
	if s.CloudRoot != "" {
		c := strings.ToLower(filepath.Clean(s.CloudRoot))
		if !hasSegment(c, "aam_sim") && !hasSegment(c, "aam_lab") {
			add("cloud_root %q is not inside an aam_sim or aam_lab folder", s.CloudRoot)
		}
	}
	if s.WakeAddr != "" {
		host, port, err := net.SplitHostPort(s.WakeAddr)
		ip := net.ParseIP(host)
		if err != nil || ip == nil || !ip.IsLoopback() || port == "" {
			add("wake_addr %q must be a loopback address with a port", s.WakeAddr)
		}
	}
	if (s.NettimeURL == "") != (s.NettimeCA == "") {
		add("nettime_url and nettime_ca go together")
	}
	if s.NettimeURL != "" && !strings.HasPrefix(s.NettimeURL, "https://127.") {
		add("nettime_url %q must be https on a loopback address", s.NettimeURL)
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "\n  "))
	}
	return nil
}

func hasSegment(p, seg string) bool {
	for _, part := range strings.FieldsFunc(p, func(r rune) bool { return r == '\\' || r == '/' }) {
		if part == seg {
			return true
		}
	}
	return false
}

func loadPool(path string) (*x509.CertPool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(b) {
		return nil, fmt.Errorf("%s holds no PEM certificate", path)
	}
	return pool, nil
}

// parseFlat reads the flat key = value file internal/sim/labfile.Render writes: comments, basic strings,
// integers and booleans. A repeated key is an error.
func parseFlat(b []byte) (map[string]string, error) {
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
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("line %d: key %q repeated", i+1, k)
		}
		out[k] = v
	}
	return out, nil
}

// UseForTest loads path (as Load) and makes it this process's lab settings until restore is called. It is
// for tests of the lab wiring in other packages; it exists in lab builds only.
func UseForTest(path string) (s *Settings, restore func(), err error) {
	s, err = Load(path)
	if err != nil {
		return nil, nil, err
	}
	Current() // settle the once first, so it cannot overwrite the test's settings later
	prevS, prevErr := cur, curErr
	cur, curErr = s, nil
	return s, func() { cur, curErr = prevS, prevErr }, nil
}
