// Package doctor runs the read-only readiness checks used by `aam doctor`, setup, the support bundle and upgrade.
// Spec: docs/v2-lean/plan/02_MODULE_SPECS/19_doctor.md.
//
// C24a: the local, service and core rows of s6.2 are implemented (checks_local.go, checks_service.go).
// C24b: the cloud rows 20-23 (checks_cloud.go) and mail rows 32-35 (checks_mail.go) are implemented against the
// CloudProbe and MailProbe seams. The NAS rows (nas_connect, nas_write, nas_wol, nas_shutdown, checks_nas.go) and
// first_upload are implemented against the NASProbe seam. Doctor sits before setup in the L4 order, so it cannot
// import setup: the production NASProbe in cli wraps setup's probe code.
package doctor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/config"
	"aam/internal/paths"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/winsys"
)

// State is the result word of one check.
type State string

const (
	Pass    State = "PASS"
	Warn    State = "WARN"
	Fail    State = "FAIL"
	Skipped State = "SKIPPED"
	Info    State = "INFO" // informational: never a problem, never counted by Summarize
)

// Check is the one shape every caller uses (spec s3).
type Check struct {
	ID      string // stable lower_snake id, e.g. "config", "nas_connect" (s6.2)
	State   State
	Message string // one line, no secrets, no newline; FAIL/WARN end with the action when one exists
	Target  string // "" (global) | "cloud" | "nas"
	Quick   bool   // true if the check is part of quick mode
}

// ProbeObjectName is the single probe-file name (s1); also used by setup.
const ProbeObjectName = ".aam-install-probe"

// Constants that spec s8 places elsewhere. They are mirrored here because doctor (L4, order 1) may not import
// setup (order 2) or watchdog (order 4). Owner to confirm the single home (see report).
const (
	// MinFreeRuntimeBytes is the runtime free-space floor. The spec names it but gives no value, and no package
	// defines it yet (the runner has only MinFreeNASBytes = 5 GiB), so this is a placeholder.
	// TODO owner: confirm value.
	MinFreeRuntimeBytes int64 = 2 << 30
	TickInterval              = 60 * time.Second
	HeartbeatStaleKill        = 30 * time.Minute
	WatchdogEvery             = 10 * time.Minute
	WatchdogBootDelay         = 5 * time.Minute
)

// Timeouts bounds the run (s6.1 rule 4).
type Timeouts struct {
	PerCheck time.Duration
	Total    time.Duration
}

// WinOps is the winsys subset doctor reads (s3).
type WinOps interface {
	IsElevated() bool
	QueryService(name string) (winsys.ServiceInfo, error)
	QueryServiceConfig(name string) (winsys.ServiceConfig, error)
	AccountRights(account string) ([]string, error)
	QueryTask(name string) (winsys.TaskInfo, error)
	QueryFirewall(name string) (winsys.FirewallRuleInfo, error)
	EventSourceRegistered(name string) (bool, error)
	DiskFreeBytes(path string) (int64, error)
	ACLText(path string) (string, error)
	OwnerSID(path string) (string, error) // SID of the owner of a file or folder (#55)
	OSVersion() string
	ComputerNames() (computer, fqdn string, err error)
	LocalIPv4s() ([]net.IP, error)
	DHCPEnabled(ip net.IP) (bool, error)
}

// Deps are the injected seams of one doctor run (s3).
type Deps struct {
	Paths       paths.Paths
	Now         func() time.Time
	Win         WinOps
	LoadConfig  func(path string) (*config.Config, []config.Problem, error)
	LoadSecrets func(path string) (*secrets.Store, error)
	OpenDB      func(ctx context.Context) (*store.DB, error) // store.Open ModeTool (read only here)
	Cloud       CloudProbe
	NAS         NASProbe
	Mail        MailProbe
	Host        HostProbe
	Clock       func(ctx context.Context) clockcheck.Result
	HTTP        func(ctx context.Context, url string) (int, error)
	// SuppliedCert checks the certificate the owner supplied (2.1 B13, web.LoadSuppliedCert; doctor cannot import
	// web): present is false when none is supplied, reason is "" for a good pair. Nil leaves the row SKIPPED.
	SuppliedCert  func(now time.Time) (present bool, reason string)
	RcloneVersion func(ctx context.Context) (string, error)
	Timeouts      Timeouts
	Log           *slog.Logger
}

const (
	defaultPerCheck = 20 * time.Second
	defaultTotal    = 120 * time.Second
	maxMessageLen   = 160
)

// errNotElevated is returned by the shared DB opener when the process is not elevated (s6.1 rule 3).
var errNotElevated = errors.New("needs administrator rights")

// runState is the per-run memo shared by the rows: config, secrets and the database are loaded at most once.
// Rows run one at a time, but a timed-out row may still be running, so every field is guarded by mu.
type runState struct {
	d        Deps
	quick    bool
	elevated bool

	mu       sync.Mutex
	cfgDone  bool
	cfg      *config.Config
	cfgProbs []config.Problem
	cfgErr   error
	secDone  bool
	sec      *secrets.Store
	secErr   error
	dbDone   bool
	db       *store.DB
	dbErr    error
	// Cloud probe memo (checks_cloud.go): the dial and the prefix listing are made at most once per run.
	reachDone bool
	reachErr  error
	listDone  bool
	listRes   ListResult
	listErr   error
	// NAS connect memo (checks_nas.go): one connect per run.
	nasConnDone bool
	nasConnErr  error
}

// checkRow describes one row of the mode: its id, the gates of s6.1 and the function that computes it.
type checkRow struct {
	id       string
	target   string // "" (global) | "cloud" | "nas" (s6.2 Tgt column)
	elevated bool   // needs an elevated process (s6.1 rule 3)
	needsCfg bool   // needs a usable config.toml (s6.1 rule 2)
	fullOnly bool   // not a quick row (s6.2 Q column empty): never returned in quick mode
	fn       func(ctx context.Context, rs *runState) Check
}

// checkRows is the s6.2 order of every row this package implements so far: the C24a rows (local, service, core),
// the cloud rows (20-23), the NAS rows, mail rows (32-35), installed_state and first_upload. They sit between clock (19) and installed_state (36), in that order; first_upload is last.
func checkRows() []checkRow {
	rows := []checkRow{
		{id: "version", fn: checkVersion},
		{id: "elevated", fn: checkElevated},
		{id: "config", fn: checkConfig},
		{id: "secrets", elevated: true, needsCfg: true, fn: checkSecrets},
		{id: "database", elevated: true, fn: checkDatabase},
		{id: "runtime_disk", fn: checkRuntimeDisk},
		{id: "root_acl", elevated: true, fn: checkRootACL},
		{id: "log_folders", elevated: true, fn: checkLogFolders},
		{id: "source_folder", needsCfg: true, fn: checkSourceFolder},
		{id: "backup_privilege", elevated: true, fn: checkBackupPrivilege},
		{id: "service", elevated: true, fn: checkService},
		{id: "heartbeat", fn: checkHeartbeat},
		{id: "watchdog_task", elevated: true, fn: checkWatchdogTask},
		{id: "event_source", elevated: true, fn: checkEventSource},
		{id: "firewall", elevated: true, needsCfg: true, fn: checkFirewall},
		{id: "tls_cert", fn: checkTLSCert},
		{id: "tls_supplied", fullOnly: true, fn: checkSuppliedCert},
		{id: "network_address", fn: checkNetworkAddress},
		{id: "last_good_alerts", needsCfg: true, fn: checkLastGood},
		{id: "clock", fn: checkClock},
	}
	rows = append(rows, cloudRows()...)
	rows = append(rows, nasRows()...)
	rows = append(rows, mailRows()...)
	rows = append(rows, hostRows()...)
	rows = append(rows, checkRow{id: "installed_state", needsCfg: true, fn: checkInstalledState})
	return append(rows, firstUploadRows()...)
}

// Run returns every check of the mode in the fixed s6.2 order. It never returns an error.
func Run(ctx context.Context, d Deps, quick bool) []Check {
	start := time.Now()
	if d.Now == nil {
		d.Now = time.Now
	}
	perCheck := d.Timeouts.PerCheck
	if perCheck <= 0 {
		perCheck = defaultPerCheck
	}
	total := d.Timeouts.Total
	if total <= 0 {
		total = defaultTotal
	}
	totalCtx, cancel := context.WithTimeout(ctx, total)
	defer cancel()

	rs := &runState{d: d, quick: quick}
	defer rs.closeDB()
	rs.elevated = isElevated(d.Win)

	rows := checkRows()
	out := make([]Check, 0, len(rows))
	for _, r := range rows {
		if quick && r.fullOnly {
			continue
		}
		out = append(out, rs.runRow(ctx, totalCtx, r, perCheck))
	}

	fail, warn, skipped := Summarize(out)
	pass := 0
	for _, c := range out {
		if c.State == Pass {
			pass++
		}
	}
	if d.Log != nil {
		mode := "full"
		if quick {
			mode = "quick"
		}
		d.Log.Info("doctor", "mode", mode, "pass", pass, "warn", warn, "fail", fail, "skipped", skipped,
			"elapsed_ms", time.Since(start).Milliseconds())
	}
	return out
}

// isElevated reads the elevation flag; a panic in the seam counts as not elevated.
func isElevated(w WinOps) (ok bool) {
	if w == nil {
		return false
	}
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return w.IsElevated()
}

// runRow evaluates one row under the per-check and total limits and always returns exactly one Check for it.
func (rs *runState) runRow(parent, totalCtx context.Context, r checkRow, perCheck time.Duration) Check {
	t0 := time.Now()
	c := rs.evalRow(parent, totalCtx, r, perCheck)
	c.ID = r.id
	c.Target = r.target
	c.Quick = !r.fullOnly
	c.Message = sanitize(c.Message)
	if rs.d.Log != nil {
		// F28: a check that is not a pass is written at INFO with its message (Debug is not written to the log).
		if c.State != Pass {
			rs.d.Log.Info("doctor check", "event", "doctor", "check", r.id, "result", string(c.State), "message", c.Message,
				"elapsed_ms", time.Since(t0).Milliseconds())
		}
	}
	return c
}

func (rs *runState) evalRow(parent, totalCtx context.Context, r checkRow, perCheck time.Duration) Check {
	switch {
	case parent.Err() != nil:
		return skipf("cancelled")
	case totalCtx.Err() != nil:
		return skipf("the time limit for all checks ended")
	case r.elevated && !rs.elevated:
		return skipf("this check needs administrator rights. Run aam doctor as administrator.")
	}

	rowCtx, cancelRow := context.WithTimeout(totalCtx, perCheck)
	defer cancelRow()
	done := make(chan Check, 1)
	go func() { done <- rs.runGuarded(rowCtx, r) }()

	select {
	case c := <-done:
		return c
	case <-rowCtx.Done():
		switch {
		case parent.Err() != nil:
			return skipf("cancelled")
		case totalCtx.Err() != nil:
			return skipf("the time limit for all checks ended")
		default:
			return skipf("timed out after %.1f s", perCheck.Seconds())
		}
	}
}

// runGuarded runs one row function, applying the config gate and turning a panic into a FAIL row.
func (rs *runState) runGuarded(ctx context.Context, r checkRow) (c Check) {
	defer func() {
		if p := recover(); p != nil {
			if rs.d.Log != nil {
				rs.d.Log.Error("doctor check panicked", "check", r.id, "panic", fmt.Sprint(p),
					"stack", string(debug.Stack()))
			}
			c = Check{State: Fail, Message: "the check failed inside AAM Backup: " + r.id}
		}
	}()
	if r.needsCfg {
		if _, ok := rs.configUsable(); !ok {
			return skipf("needs the settings")
		}
	}
	return r.fn(ctx, rs)
}

// Summarize counts FAIL, WARN and SKIPPED. PASS and INFO are not counted.
func Summarize(cs []Check) (fail, warn, skipped int) {
	for _, c := range cs {
		switch c.State {
		case Fail:
			fail++
		case Warn:
			warn++
		case Skipped:
			skipped++
		}
	}
	return fail, warn, skipped
}

// TargetsReady is true when no FAIL is in the global rows or in the rows of target.
func TargetsReady(cs []Check, target string) bool {
	for _, c := range cs {
		if c.State != Fail {
			continue
		}
		if c.Target == "" || c.Target == target {
			return false
		}
	}
	return true
}

// FormatLine returns "<STATE>  <id>  <message>".
func FormatLine(c Check) string {
	return fmt.Sprintf("%s  %s  %s", c.State, c.ID, c.Message)
}

// sanitize enforces the s6.3 detail rules: one ASCII line, at most 160 characters, no trailing period.
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			b.WriteByte(' ')
		case r < 0x20 || r > 0x7e:
			b.WriteByte('?')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if len(out) > maxMessageLen {
		out = out[:maxMessageLen]
	}
	return strings.TrimRight(out, ". ")
}

func passf(format string, a ...any) Check {
	return Check{State: Pass, Message: sanitize(fmt.Sprintf(format, a...))}
}

func warnf(format string, a ...any) Check {
	return Check{State: Warn, Message: sanitize(fmt.Sprintf(format, a...))}
}

func failf(format string, a ...any) Check {
	return Check{State: Fail, Message: sanitize(fmt.Sprintf(format, a...))}
}

func skipf(format string, a ...any) Check {
	return Check{State: Skipped, Message: sanitize(fmt.Sprintf(format, a...))}
}

// configUsable returns the loaded config when it exists and has no error-severity problem (s10 config invalid).
func (rs *runState) configUsable() (*config.Config, bool) {
	cfg, probs, err := rs.loadConfig()
	if err != nil || cfg == nil {
		return nil, false
	}
	for _, p := range probs {
		if p.Severity == config.SevError {
			return nil, false
		}
	}
	return cfg, true
}

func (rs *runState) loadConfig() (*config.Config, []config.Problem, error) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.cfgDone {
		rs.cfgDone = true
		if rs.d.LoadConfig == nil {
			rs.cfgErr = errors.New("config loader not wired")
		} else {
			rs.cfg, rs.cfgProbs, rs.cfgErr = rs.d.LoadConfig(rs.d.Paths.Config())
		}
	}
	return rs.cfg, rs.cfgProbs, rs.cfgErr
}

func (rs *runState) secretsStore() (*secrets.Store, error) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.secDone {
		rs.secDone = true
		if rs.d.LoadSecrets == nil {
			rs.secErr = errors.New("secrets loader not wired")
		} else {
			rs.sec, rs.secErr = rs.d.LoadSecrets(rs.d.Paths.Secrets())
		}
	}
	return rs.sec, rs.secErr
}

// openDB opens the database once per run (ModeTool, read only here). It refuses when the process is not elevated.
func (rs *runState) openDB(ctx context.Context) (*store.DB, error) {
	if !rs.elevated {
		return nil, errNotElevated
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.dbDone {
		rs.dbDone = true
		if rs.d.OpenDB == nil {
			rs.dbErr = errors.New("database opener not wired")
		} else {
			rs.db, rs.dbErr = rs.d.OpenDB(ctx)
			if rs.dbErr == nil && rs.db == nil {
				rs.dbErr = errors.New("no database handle")
			}
		}
	}
	return rs.db, rs.dbErr
}

func (rs *runState) closeDB() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.db != nil {
		_ = rs.db.Close()
		rs.db = nil
	}
}

func (rs *runState) now() time.Time {
	if rs.d.Now == nil {
		return time.Now()
	}
	return rs.d.Now()
}
