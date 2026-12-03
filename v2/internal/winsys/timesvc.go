package winsys

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Time facts for the clock verdict (P166, P171): whether this machine is a domain controller, and the Windows
// Time service status (read-only). The two actions, StartTimeService and Resync, exist for P166 (5) on a
// machine that is NOT a domain controller; the caller (core/clockwatch) must never call them on a domain
// controller or when the role could not be read (P171). Nothing here sets the clock.

// DefaultTimeQueryLimit bounds each query below.
const DefaultTimeQueryLimit = 60 * time.Second

// ErrTimeQuery: a domain role or time service query failed or its output could not be read.
var ErrTimeQuery = errors.New("winsys: time query failed")

// TimeQuery runs the read-only queries. The zero value uses Windows PowerShell 5.1 and w32tm; the function
// fields exist so tests can script the tool output. Off Windows both runners return an error.
type TimeQuery struct {
	PowerShell func(ctx context.Context, script string, env []string, limit time.Duration) ToolResult
	Tool       func(ctx context.Context, name string, args []string, limit time.Duration) ToolResult
	Limit      time.Duration
	// QuerySvc and StartSvc replace QueryService and StartService in tests.
	QuerySvc func(name string) (ServiceInfo, error)
	StartSvc func(name string) error
}

func (q TimeQuery) ps() func(context.Context, string, []string, time.Duration) ToolResult {
	if q.PowerShell != nil {
		return q.PowerShell
	}
	return RunPowerShell
}

func (q TimeQuery) tool() func(context.Context, string, []string, time.Duration) ToolResult {
	if q.Tool != nil {
		return q.Tool
	}
	return RunSystemTool
}

func (q TimeQuery) limit() time.Duration {
	if q.Limit > 0 {
		return q.Limit
	}
	return DefaultTimeQueryLimit
}

// psDomainRole writes exactly one line "AAMROLE:<n>" with Win32_ComputerSystem.DomainRole.
const psDomainRole = `$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$r = [int](Get-CimInstance -ClassName Win32_ComputerSystem).DomainRole
[Console]::Out.Write('AAMROLE:' + $r + "` + "`" + `n")
`

const domainRolePrefix = "AAMROLE:"

// ParseDomainRole reads the single "AAMROLE:<n>" line. Only a clean integer 0-5 is accepted; a missing,
// repeated or malformed line is an error.
func ParseDomainRole(stdout string) (int, error) {
	role, found := -1, false
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, domainRolePrefix) {
			continue
		}
		if found {
			return -1, fmt.Errorf("%w: repeated domain role line", ErrTimeQuery)
		}
		found = true
		v := line[len(domainRolePrefix):]
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 5 || strconv.Itoa(n) != v {
			return -1, fmt.Errorf("%w: domain role %q", ErrTimeQuery, v)
		}
		role = n
	}
	if !found {
		return -1, fmt.Errorf("%w: no domain role line", ErrTimeQuery)
	}
	return role, nil
}

// IsDCRole reports whether a Win32_ComputerSystem.DomainRole value is a domain controller (4 backup, 5
// primary).
func IsDCRole(role int) bool { return role == 4 || role == 5 }

// IsDomainController reads Win32_ComputerSystem.DomainRole. On an error the caller must treat the machine as a
// domain controller: the program then never changes the time (P171).
func (q TimeQuery) IsDomainController(ctx context.Context) (bool, error) {
	res := q.ps()(ctx, psDomainRole, nil, q.limit())
	if err := toolErr(res); err != nil {
		return false, err
	}
	role, err := ParseDomainRole(res.Stdout)
	if err != nil {
		return false, err
	}
	return IsDCRole(role), nil
}

// IsDomainController is TimeQuery{}.IsDomainController.
func IsDomainController(ctx context.Context) (bool, error) {
	return TimeQuery{}.IsDomainController(ctx)
}

// TimeServiceStatus is the part of `w32tm /query /status /verbose` the clock verdict reads. Each field has a
// Known flag: a missing or unspecified field is unknown, never assumed fine.
type TimeServiceStatus struct {
	Source      string // e.g. "time.windows.com,0x9", "Local CMOS Clock", "Free-running System Clock"
	SourceKnown bool
	Leap        int // 0 no warning, 3 not synchronised
	LeapKnown   bool
	// LastSyncText is the raw "Last Successful Sync Time" value. Its date layout follows the machine's
	// locale (for example 03-12-2026 is ambiguous), so it is kept as text, not parsed.
	LastSyncText  string
	LastSyncKnown bool
	// SinceLastGoodSync is "Time since Last Good Sync Time" (seconds, a locale-neutral number).
	SinceLastGoodSync      time.Duration
	SinceLastGoodSyncKnown bool
}

// LocalSource reports whether the source is the machine's own clock (no external time source).
func (s TimeServiceStatus) LocalSource() bool {
	if !s.SourceKnown {
		return false
	}
	src := strings.ToLower(s.Source)
	return strings.Contains(src, "local cmos clock") || strings.Contains(src, "free-running system clock")
}

// Synchronised reports (synced, known): known only when the leap indicator was read; synced when it is not 3
// and the source is external.
func (s TimeServiceStatus) Synchronised() (synced, known bool) {
	if !s.LeapKnown {
		return false, false
	}
	if s.Leap == 3 {
		return false, true
	}
	if !s.SourceKnown {
		return false, false
	}
	return !s.LocalSource(), true
}

// ParseTimeServiceStatus parses English `w32tm /query /status /verbose` output by field name. Each line is
// split at its first colon; the label must match exactly (so "Time Source Flags" is not "Source"). An empty
// value or "unspecified" leaves the field unknown.
func ParseTimeServiceStatus(stdout string) TimeServiceStatus {
	var s TimeServiceStatus
	for _, line := range strings.Split(stdout, "\n") {
		i := strings.Index(line, ":")
		if i <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:i])
		val := strings.TrimSpace(line[i+1:])
		if val == "" || strings.EqualFold(val, "unspecified") {
			continue
		}
		switch key {
		case "Source":
			s.Source, s.SourceKnown = val, true
		case "Leap Indicator":
			if n, ok := leadingInt(val); ok {
				s.Leap, s.LeapKnown = n, true
			}
		case "Last Successful Sync Time":
			s.LastSyncText, s.LastSyncKnown = val, true
		case "Time since Last Good Sync Time":
			if d, ok := parseSeconds(val); ok {
				s.SinceLastGoodSync, s.SinceLastGoodSyncKnown = d, true
			}
		}
	}
	return s
}

// leadingInt reads the integer at the start of v ("3(not synchronized)" -> 3).
func leadingInt(v string) (int, bool) {
	end := 0
	for end < len(v) && v[end] >= '0' && v[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(v[:end])
	return n, err == nil
}

// parseSeconds reads "5262.7658930s" (or with a decimal comma) as a duration.
func parseSeconds(v string) (time.Duration, bool) {
	v = strings.TrimSuffix(strings.TrimSpace(v), "s")
	v = strings.Replace(v, ",", ".", 1)
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 {
		return 0, false
	}
	return time.Duration(f * float64(time.Second)), true
}

// w32tmStatusArgs is the fixed, read-only query; no other w32tm arguments are run from here.
var w32tmStatusArgs = []string{"/query", "/status", "/verbose"}

// TimeServiceStatus runs `w32tm /query /status /verbose`. A stopped Windows Time service makes w32tm fail
// (returned as an error); fields absent from the output are unknown.
func (q TimeQuery) TimeServiceStatus(ctx context.Context) (TimeServiceStatus, error) {
	res := q.tool()(ctx, "w32tm", w32tmStatusArgs, q.limit())
	if err := toolErr(res); err != nil {
		return TimeServiceStatus{}, err
	}
	return ParseTimeServiceStatus(res.Stdout), nil
}

// QueryTimeServiceStatus is TimeQuery{}.TimeServiceStatus.
func QueryTimeServiceStatus(ctx context.Context) (TimeServiceStatus, error) {
	return TimeQuery{}.TimeServiceStatus(ctx)
}

func toolErr(res ToolResult) error {
	switch {
	case res.SpawnErr != nil:
		return fmt.Errorf("%w: %v", ErrTimeQuery, res.SpawnErr)
	case res.TimedOut:
		return fmt.Errorf("%w: timed out", ErrTimeQuery)
	case res.Exit != 0:
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return fmt.Errorf("%w: exit %d: %s", ErrTimeQuery, res.Exit, msg)
	}
	return nil
}

// TimeServiceName is the Windows Time service.
const TimeServiceName = "W32Time"

// w32tmResyncArgs asks the time service to resync and returns at once: there is no documented source for the
// exit codes of a waiting /resync, so the caller measures the clock again afterwards (PROGRESS, P166 research).
var w32tmResyncArgs = []string{"/resync", "/nowait"}

// StartTimeService starts the Windows Time service when it is not running (a workgroup server stops it at
// boot). Never call it on a domain controller (P171).
func (q TimeQuery) StartTimeService(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	query, start := QueryService, StartService
	if q.QuerySvc != nil {
		query = q.QuerySvc
	}
	if q.StartSvc != nil {
		start = q.StartSvc
	}
	if info, err := query(TimeServiceName); err == nil && info.State == StateRunning {
		return nil
	}
	if err := start(TimeServiceName); err != nil {
		// Started by someone else in between: running is what was wanted.
		if info, qerr := query(TimeServiceName); qerr == nil && info.State == StateRunning {
			return nil
		}
		return fmt.Errorf("%w: start %s: %v", ErrTimeQuery, TimeServiceName, err)
	}
	return nil
}

// Resync runs `w32tm /resync /nowait`. Never call it on a domain controller (P171).
func (q TimeQuery) Resync(ctx context.Context) error {
	return toolErr(q.tool()(ctx, "w32tm", w32tmResyncArgs, q.limit()))
}
