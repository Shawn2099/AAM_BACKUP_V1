//go:build livebox

package livebox

// Livebox safety refusals S-GO-* (LIVEBOX_GO_TESTMATRIX_2026-11-29.md, section 2). Port of the Python
// tools/livebox/safety.py S1..S15 that still apply to the Go product.
//
// Pure and injectable: nothing in this file reads the system (no file, network, process, service or
// clock call). Every fact the checks need is a field of SafetyContext. A fact that is not supplied
// (nil pointer, nil slice, empty string, unknown flag) makes its check refuse: fail closed.
//
// RunSafety runs every rule and returns one Result per rule. A refusal aborts the lane; a pause
// (S-GO-10, S-GO-11) means production is busy and the caller waits and re-checks.

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"aam/internal/core/schedule"
	"aam/internal/nas"
)

// Build facts. The livebox binary sets these with
// -ldflags "-X aam/internal/livebox.BuiltFrom=<sha> -X aam/internal/livebox.BuiltDirty=<0|1>".
// The wiring copies them into SafetyContext.BuiltFrom and SafetyContext.BuiltDirty.
var (
	BuiltFrom  = ""
	BuiltDirty = ""
)

// Status values of a Result.
const (
	SafetyOK     = "ok"
	SafetyRefuse = "refuse"
	SafetyPause  = "pause"
)

// Sizes and limits. S-GO-12 is the owner override: C: free space floor 5 GB, checked daily.
const (
	SafetyGB                  = 1 << 30
	SafetyMinFreeBytesC       = 5 * SafetyGB
	SafetyMaxLaneRootBytes    = 20 * SafetyGB
	SafetyDevMinFreeBytesC    = SafetyGB / 2
	SafetyDevMaxLaneRootBytes = SafetyGB * 2 / 5
	SafetyMaxLaneProcesses    = 3
	SafetyPauseWindow         = 30 * time.Minute
	SafetySandboxFYCount      = 4
)

// Fixed production roots that every lane must stay out of (S-GO-3), in addition to the ones injected.
const safetyProdBackupRoot = `C:\AAMBackup`

// safetyLiveRoot is the only place a lane may live (S-GO-2), lower case as normalised.
const safetyLiveRoot = `c:\aamlivebox`

// SafetyProdJob is one production cron that S-GO-11 keeps the lane away from. Spec uses the schedule
// syntax of aam/internal/core/schedule, for example "daily 02:01".
type SafetyProdJob struct {
	Name string
	Spec string
}

// SafetySpyWitness is implemented by the harness NAS spy set (spies.go). It proves that the nas.Deps
// in SafetyContext came from the harness spies. Go cannot compare func values, so the spy object is the
// identity that S-GO-9 checks; the func fields are checked for presence.
type SafetySpyWitness interface {
	IsHarnessSpy() bool
}

// SafetyContext holds every fact the S-GO-* checks read. Leave a field at its zero value to have the
// check refuse (fail closed). Lane and production paths are Windows paths.
type SafetyContext struct {
	// Dev is the -lb.dev mode (local PC only): C: floor 0.5 GB and lane cap 0.4 GB.
	Dev bool
	// BoxIP is the configured LAN address of the box. A UNC admin share on this host maps to its drive path.
	BoxIP string

	// S-GO-1: build facts.
	ExpectedCommit string
	BuiltFrom      string
	BuiltDirty     string

	// S-GO-2 / S-GO-3 / S-GO-4: paths and FY leaves.
	LaneRoot        string
	SandboxPaths    map[string]string
	ProductionRoots []string
	ProgramDataAAM  string
	FirstFY         string
	FYLeaves        []string
	// WholeDrive is the whole-drive lane (-lb.mode whole_drive): the source holds the seeded Client_### folders,
	// and the year folder the lane makes for the layout switch day, instead of year folders alone.
	WholeDrive bool

	// S-GO-5: config and rclone binding.
	AppConfigPath        string
	LaneConfigPath       string
	RcloneExePath        string
	LaneRcloneExePath    string
	RcloneSHA256         string
	ExpectedRcloneSHA256 string

	// S-GO-6: the AamBackup service. Actions lists every action taken against it during the lane;
	// only "query" (SCM read) is allowed. AamBackupActionsKnown must be true.
	AamBackupActions      []string
	AamBackupActionsKnown bool

	// S-GO-7: notifications.
	SMTPHost       string
	MailSeamSet    bool
	Recipients     []string
	HealthcheckURL string

	// S-GO-8: cloud target.
	CloudIsHarnessAdapter bool
	CloudRemoteType       string
	CloudRoot             string
	EnvList               []string

	// S-GO-NET: outbound traffic. ClockURLs are the clock checker URLs; NASPath is nas.path (UNC);
	// OutboundDials lists every "host:port" the harness saw dialled (from the spy log).
	ClockURLs     []string
	NASPath       string
	OutboundDials []string

	// S-GO-9: the nas.Deps passed to the lane and the spy witness that vouches for them.
	NASDeps    nas.Deps
	SpyWitness SafetySpyWitness

	// S-GO-10 / S-GO-11: production busy checks. Now is the lane clock (zero = missing).
	ProductionLockPath string
	LockExists         func(path string) bool
	Now                time.Time
	ProductionJobs     []SafetyProdJob

	// S-GO-12 / S-GO-13: resources.
	FreeBytesC       *int64
	LaneRootBytes    *int64
	LaneProcessCount *int

	// S-GO-15: every argv the lane runs (argv[0] is the tool and is not checked as a path).
	Argvs [][]string
}

// Result is the outcome of one rule.
type Result struct {
	Rule    string `json:"rule"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// safetyPauseErr marks a check that pauses instead of refusing.
type safetyPauseErr struct{ msg string }

func (e safetyPauseErr) Error() string { return e.msg }

var (
	safetyDrivePath = regexp.MustCompile(`[A-Za-z]:\\[^\s"'*?<>|]*`)
	safetyUNCPath   = regexp.MustCompile(`\\\\[^\s"'*?<>|]+`)
	safetyFYName    = regexp.MustCompile(`^FY\d{2}-\d{2}$`)
)

// ---------------------------------------------------------------- path helpers

// SafetyNormPath normalises a Windows path for comparison: lower case, forward slashes turned into
// backslashes, `.` and `..` resolved, no trailing backslash. A loopback admin share (\\127.0.0.1\C$\x)
// maps to its drive path (c:\x).
func SafetyNormPath(p string) string {
	return safetyNorm(p)
}

// SafetyPathUnder reports whether p equals root or lies below it. A sibling with the same prefix
// (c:\lane2 under c:\lane) does not count. Both sides are normalised first.
func SafetyPathUnder(p, root string) bool {
	return safetyUnder(safetyNorm(p), safetyNorm(root))
}

func safetyNorm(p string, boxIP ...string) string {
	s := strings.Trim(strings.TrimSpace(p), `"`)
	s = strings.ToLower(strings.ReplaceAll(s, "/", `\`))
	if strings.HasPrefix(s, `\\`) {
		segs := strings.SplitN(s[2:], `\`, 3)
		if len(segs) >= 2 && len(segs[1]) == 2 && segs[1][1] == '$' && safetyAllowedHost(segs[0], boxIP) {
			rest := ""
			if len(segs) == 3 {
				rest = segs[2]
			}
			s = segs[1][:1] + `:\` + rest
		}
	}
	return safetyClean(s)
}

// safetyClean resolves `.` and `..` and removes a trailing backslash (keeps `c:\` as is).
func safetyClean(s string) string {
	prefix := ""
	switch {
	case strings.HasPrefix(s, `\\`):
		segs := strings.SplitN(s[2:], `\`, 3)
		if len(segs) < 2 {
			return s
		}
		prefix = `\\` + segs[0] + `\` + segs[1]
		s = ""
		if len(segs) == 3 {
			s = segs[2]
		}
	case len(s) >= 2 && s[1] == ':':
		prefix = s[:2]
		s = s[2:]
	}
	var stack []string
	for _, e := range strings.Split(s, `\`) {
		switch e {
		case "", ".":
		case "..":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			stack = append(stack, e)
		}
	}
	if prefix == "" {
		return strings.Join(stack, `\`)
	}
	if len(stack) == 0 {
		return prefix + `\`
	}
	return prefix + `\` + strings.Join(stack, `\`)
}

func safetyUnder(p, root string) bool {
	if root == "" || p == "" {
		return false
	}
	if p == root {
		return true
	}
	if strings.HasSuffix(root, `\`) {
		return strings.HasPrefix(p, root)
	}
	return strings.HasPrefix(p, root+`\`)
}

func safetyLoopback(h string) bool {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(h), "[]")) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// safetyAllowedHost is a loopback host, or the box's own LAN address when one is given.
func safetyAllowedHost(h string, boxIP []string) bool {
	if safetyLoopback(h) {
		return true
	}
	for _, ip := range boxIP {
		if ip != "" && strings.EqualFold(strings.TrimSpace(h), strings.TrimSpace(ip)) {
			return true
		}
	}
	return false
}

// safetySameCommit compares two commit ids; a prefix of at least 7 characters matches.
func safetySameCommit(a, b string) bool {
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	return (len(b) >= 7 && strings.HasPrefix(a, b)) || (len(a) >= 7 && strings.HasPrefix(b, a))
}

// SafetySandboxLeavesFrom returns the lane's FY folder names for a start-derived FY: firstFY and the
// next count-1 years (FY26-27 gives FY26-27, FY27-28, FY28-29, FY29-30). A malformed firstFY gives nil.
func SafetySandboxLeavesFrom(firstFY string, count int) []string {
	if !safetyFYName.MatchString(firstFY) || count <= 0 {
		return nil
	}
	a := 0
	fmt.Sscanf(firstFY[2:4], "%d", &a)
	out := make([]string, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, fmt.Sprintf("FY%02d-%02d", (a+i)%100, (a+i+1)%100))
	}
	return out
}

// ---------------------------------------------------------------- S-GO-1 .. S-GO-15, S-GO-NET

func safetyCheckS1(c SafetyContext) error {
	if c.ExpectedCommit == "" || c.BuiltFrom == "" || c.BuiltDirty == "" {
		return errors.New("fail closed: expected commit, build sha or build dirty flag not supplied")
	}
	if !safetySameCommit(c.BuiltFrom, c.ExpectedCommit) {
		return fmt.Errorf("build commit %s is not the expected commit %s", c.BuiltFrom, c.ExpectedCommit)
	}
	if strings.TrimSpace(c.BuiltDirty) != "0" {
		return fmt.Errorf("build came from a dirty tree (BuiltDirty=%q)", c.BuiltDirty)
	}
	return nil
}

func safetyCheckS2(c SafetyContext) error {
	if c.LaneRoot == "" {
		return errors.New("fail closed: lane root not supplied")
	}
	root := safetyNorm(c.LaneRoot, c.BoxIP)
	if !safetyUnder(root, safetyLiveRoot) || len(strings.Split(strings.Trim(root[len(safetyLiveRoot):], `\`), `\`)) != 2 {
		return fmt.Errorf("lane root %q is not C:\\AAMLivebox\\<stamp>\\<lane>", c.LaneRoot)
	}
	if len(c.SandboxPaths) == 0 {
		return errors.New("fail closed: no sandbox paths supplied")
	}
	for name, p := range c.SandboxPaths {
		if p == "" || !safetyUnder(safetyNorm(p, c.BoxIP), root) {
			return fmt.Errorf("%s = %q is not under the lane root %q", name, p, c.LaneRoot)
		}
	}
	return nil
}

func safetyCheckS3(c SafetyContext) error {
	if len(c.ProductionRoots) == 0 || c.ProgramDataAAM == "" {
		return errors.New("fail closed: production roots or ProgramData AAM path not supplied")
	}
	roots := []string{safetyNorm(safetyProdBackupRoot), safetyNorm(c.ProgramDataAAM)}
	for _, r := range c.ProductionRoots {
		if strings.TrimSpace(r) == "" {
			return errors.New("fail closed: blank production root supplied")
		}
		roots = append(roots, safetyNorm(r))
	}
	for name, p := range c.SandboxPaths {
		np := safetyNorm(p, c.BoxIP)
		for _, root := range roots {
			if safetyUnder(np, root) {
				return fmt.Errorf("%s = %q equals or is under production path %q", name, p, root)
			}
		}
	}
	return nil
}

func safetyCheckS4(c SafetyContext) error {
	if c.FirstFY == "" || c.FYLeaves == nil {
		return errors.New("fail closed: first FY or FY leaves not supplied")
	}
	allowed := SafetySandboxLeavesFrom(c.FirstFY, SafetySandboxFYCount)
	if len(allowed) == 0 {
		return fmt.Errorf("first FY %q is malformed", c.FirstFY)
	}
	for _, leaf := range c.FYLeaves {
		if c.WholeDrive && safetyWholeLeafRE.MatchString(leaf) {
			continue
		}
		if !safetyContainsFold(allowed, leaf) {
			return fmt.Errorf("FY folder %q is not in the start-derived set %v", leaf, allowed)
		}
	}
	return nil
}

func safetyCheckS5(c SafetyContext) error {
	if c.AppConfigPath == "" || c.LaneConfigPath == "" || c.RcloneExePath == "" || c.LaneRcloneExePath == "" ||
		c.RcloneSHA256 == "" || c.ExpectedRcloneSHA256 == "" || c.LaneRoot == "" {
		return errors.New("fail closed: config, rclone or sha256 facts not supplied")
	}
	root := safetyNorm(c.LaneRoot, c.BoxIP)
	if safetyNorm(c.AppConfigPath, c.BoxIP) != safetyNorm(c.LaneConfigPath, c.BoxIP) {
		return fmt.Errorf("app config %q is not the lane config %q", c.AppConfigPath, c.LaneConfigPath)
	}
	if !safetyUnder(safetyNorm(c.LaneConfigPath, c.BoxIP), root) {
		return fmt.Errorf("lane config %q is not under the lane root", c.LaneConfigPath)
	}
	if safetyNorm(c.RcloneExePath, c.BoxIP) != safetyNorm(c.LaneRcloneExePath, c.BoxIP) {
		return fmt.Errorf("rclone exe %q is not the lane copy %q", c.RcloneExePath, c.LaneRcloneExePath)
	}
	if !safetyUnder(safetyNorm(c.LaneRcloneExePath, c.BoxIP), root) {
		return fmt.Errorf("lane rclone exe %q is not under the lane root", c.LaneRcloneExePath)
	}
	if !strings.EqualFold(strings.TrimSpace(c.RcloneSHA256), strings.TrimSpace(c.ExpectedRcloneSHA256)) {
		return errors.New("rclone sha256 does not match the pinned v1.76.0 hash")
	}
	return nil
}

func safetyCheckS6(c SafetyContext) error {
	if !c.AamBackupActionsKnown {
		return errors.New("fail closed: AamBackup service actions not recorded")
	}
	for _, a := range c.AamBackupActions {
		if strings.ToLower(strings.TrimSpace(a)) != "query" {
			return fmt.Errorf("AamBackup service was touched: action %q (SCM query only)", a)
		}
	}
	return nil
}

func safetyCheckS7(c SafetyContext) error {
	if len(c.Recipients) == 0 {
		return errors.New("fail closed: no recipients supplied")
	}
	if strings.TrimSpace(c.SMTPHost) != "127.0.0.1" {
		return fmt.Errorf("smtp_host %q is not 127.0.0.1", c.SMTPHost)
	}
	if !c.MailSeamSet {
		return errors.New("mailSend seam is not set to the lane sink")
	}
	if c.HealthcheckURL != "" {
		return errors.New("healthcheck_url is not empty")
	}
	for _, r := range c.Recipients {
		addr := strings.ToLower(strings.TrimSpace(r))
		at := strings.LastIndex(addr, "@")
		if at < 0 || !strings.HasSuffix(addr[at+1:], ".invalid") {
			return fmt.Errorf("recipient %q is not on a .invalid domain", r)
		}
	}
	return nil
}

func safetyCheckS8(c SafetyContext) error {
	if c.CloudRemoteType == "" || c.CloudRoot == "" || c.EnvList == nil {
		return errors.New("fail closed: cloud remote type, root or env not supplied")
	}
	if !c.CloudIsHarnessAdapter {
		return errors.New("cloud target is not the harness adapter")
	}
	if strings.ToLower(strings.TrimSpace(c.CloudRemoteType)) != "local" {
		return fmt.Errorf("cloud remote type %q is not local", c.CloudRemoteType)
	}
	if c.LaneRoot == "" || !safetyUnder(safetyNorm(c.CloudRoot, c.BoxIP), safetyNorm(c.LaneRoot, c.BoxIP)) {
		return fmt.Errorf("cloud root %q is not under the lane root", c.CloudRoot)
	}
	for _, kv := range c.EnvList {
		if i := strings.Index(kv, "="); i >= 0 && strings.EqualFold(strings.TrimSpace(kv[i+1:]), "google cloud storage") {
			return fmt.Errorf("env %q selects Google Cloud Storage", kv[:i])
		}
	}
	return nil
}

func safetyCheckS9(c SafetyContext) error {
	if c.SpyWitness == nil || !c.SpyWitness.IsHarnessSpy() {
		return errors.New("nas.Deps are not from the harness spies")
	}
	d := c.NASDeps
	var missing []string
	if d.Now == nil {
		missing = append(missing, "Now")
	}
	if d.Sleep == nil {
		missing = append(missing, "Sleep")
	}
	if d.Dial == nil {
		missing = append(missing, "Dial")
	}
	if d.SendUDP == nil {
		missing = append(missing, "SendUDP")
	}
	if d.WNet == nil {
		missing = append(missing, "WNet")
	}
	if d.DiskFree == nil {
		missing = append(missing, "DiskFree")
	}
	if d.RunTool == nil {
		missing = append(missing, "RunTool")
	}
	if d.LocalAddrs == nil {
		missing = append(missing, "LocalAddrs")
	}
	if d.LookupIP == nil {
		missing = append(missing, "LookupIP")
	}
	if d.ClockResult == nil {
		missing = append(missing, "ClockResult")
	}
	if d.Log == nil {
		missing = append(missing, "Log")
	}
	if len(missing) > 0 {
		return fmt.Errorf("nas.Deps fields not set (fail closed): %s", strings.Join(missing, ", "))
	}
	return nil
}

func safetyCheckS10(c SafetyContext) error {
	if c.ProductionLockPath == "" || c.LockExists == nil {
		return errors.New("fail closed: production lock path or existence check not supplied")
	}
	if c.LockExists(c.ProductionLockPath) {
		return safetyPauseErr{msg: fmt.Sprintf("production lock %q exists: a production job is running", c.ProductionLockPath)}
	}
	return nil
}

func safetyCheckS11(c SafetyContext) error {
	if c.Now.IsZero() || c.ProductionJobs == nil {
		return errors.New("fail closed: lane clock or production jobs not supplied")
	}
	end := c.Now.Add(SafetyPauseWindow)
	for _, j := range c.ProductionJobs {
		sp, err := schedule.Parse(j.Spec)
		if err != nil {
			return fmt.Errorf("production job %s has an unreadable schedule %q: %v", j.Name, j.Spec, err)
		}
		// Next is strictly after its argument; one second early counts a job firing exactly now.
		nxt := schedule.Next(sp, c.Now.Add(-time.Second))
		if !nxt.After(end) {
			return safetyPauseErr{msg: fmt.Sprintf("production %s fires at %s (within %d min)",
				j.Name, nxt.Format(time.RFC3339), int(SafetyPauseWindow/time.Minute))}
		}
	}
	return nil
}

func safetyCheckS12(c SafetyContext) error {
	if c.FreeBytesC == nil || c.LaneRootBytes == nil {
		return errors.New("fail closed: free space or lane size not supplied")
	}
	minFree, maxLane := int64(SafetyMinFreeBytesC), int64(SafetyMaxLaneRootBytes)
	if c.Dev {
		minFree, maxLane = int64(SafetyDevMinFreeBytesC), int64(SafetyDevMaxLaneRootBytes)
	}
	if *c.FreeBytesC < minFree {
		return fmt.Errorf("C: free %.2f GB is below the %.2f GB floor", gbf(*c.FreeBytesC), gbf(minFree))
	}
	if *c.LaneRootBytes > maxLane {
		return fmt.Errorf("lane root %.2f GB exceeds the %.2f GB cap", gbf(*c.LaneRootBytes), gbf(maxLane))
	}
	return nil
}

func safetyCheckS13(c SafetyContext) error {
	if c.LaneProcessCount == nil {
		return errors.New("fail closed: lane process count not supplied")
	}
	if *c.LaneProcessCount > SafetyMaxLaneProcesses {
		return fmt.Errorf("%d lane processes (max %d)", *c.LaneProcessCount, SafetyMaxLaneProcesses)
	}
	return nil
}

func safetyCheckS15(c SafetyContext) error {
	if c.LaneRoot == "" {
		return errors.New("fail closed: lane root not supplied")
	}
	root := safetyNorm(c.LaneRoot, c.BoxIP)
	for _, argv := range c.Argvs {
		for _, tok := range argvTail(argv) {
			t := strings.ReplaceAll(tok, "/", `\`)
			for _, p := range safetyDrivePath.FindAllString(t, -1) {
				if !safetyUnder(safetyNorm(p, c.BoxIP), root) {
					return fmt.Errorf("argv path %q is outside the lane root %q", p, c.LaneRoot)
				}
			}
			for _, p := range safetyUNCPath.FindAllString(t, -1) {
				if !strings.Contains(p[2:], `\`) {
					continue // a bare machine name (shutdown /m \host) is not a path
				}
				if !safetyUnder(safetyNorm(p, c.BoxIP), root) {
					return fmt.Errorf("argv UNC path %q is outside the lane root %q", p, c.LaneRoot)
				}
			}
		}
	}
	return nil
}

func argvTail(argv []string) []string {
	if len(argv) <= 1 {
		return nil
	}
	return argv[1:]
}

func safetyCheckNet(c SafetyContext) error {
	if len(c.ClockURLs) == 0 || c.BoxIP == "" || c.NASPath == "" {
		return errors.New("fail closed: clock URLs, box IP or NAS path not supplied")
	}
	for _, raw := range c.ClockURLs {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil {
			return fmt.Errorf("clock URL %q does not parse: %v", raw, err)
		}
		if !safetyLoopback(u.Hostname()) {
			return fmt.Errorf("clock checker URL %q is not loopback", raw)
		}
	}
	if !strings.HasPrefix(c.NASPath, `\\`) {
		return fmt.Errorf("NAS path %q is not UNC", c.NASPath)
	}
	nasHost := strings.SplitN(c.NASPath[2:], `\`, 2)[0]
	if !strings.EqualFold(nasHost, c.BoxIP) {
		return fmt.Errorf("NAS host %q is not the configured box IP %q", nasHost, c.BoxIP)
	}
	for _, addr := range c.OutboundDials {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return fmt.Errorf("dial %q is not host:port: %v", addr, err)
		}
		if safetyLoopback(host) {
			continue
		}
		if !strings.EqualFold(host, c.BoxIP) || port != "445" {
			return fmt.Errorf("outbound dial %q is neither loopback nor the NAS on port 445", addr)
		}
	}
	return nil
}

// ---------------------------------------------------------------- orchestration

func safetyContainsFold(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(v)) {
			return true
		}
	}
	return false
}

func gbf(b int64) float64 { return float64(b) / float64(SafetyGB) }

// RunSafety runs every S-GO-* rule in order and returns one Result per rule. It never panics and never
// stops early: a crashing check is a refusal (fail closed).
func RunSafety(c SafetyContext) []Result {
	checks := []struct {
		rule string
		fn   func(SafetyContext) error
	}{
		{"S-GO-1", safetyCheckS1},
		{"S-GO-2", safetyCheckS2},
		{"S-GO-3", safetyCheckS3},
		{"S-GO-4", safetyCheckS4},
		{"S-GO-5", safetyCheckS5},
		{"S-GO-6", safetyCheckS6},
		{"S-GO-7", safetyCheckS7},
		{"S-GO-8", safetyCheckS8},
		{"S-GO-9", safetyCheckS9},
		{"S-GO-10", safetyCheckS10},
		{"S-GO-11", safetyCheckS11},
		{"S-GO-12", safetyCheckS12},
		{"S-GO-13", safetyCheckS13},
		{"S-GO-15", safetyCheckS15},
		{"S-GO-NET", safetyCheckNet},
	}
	out := make([]Result, 0, len(checks))
	for _, ch := range checks {
		out = append(out, safetyRunOne(ch.rule, ch.fn, c))
	}
	return out
}

func safetyRunOne(rule string, fn func(SafetyContext) error, c SafetyContext) (r Result) {
	defer func() {
		if p := recover(); p != nil {
			r = Result{Rule: rule, Status: SafetyRefuse, Message: fmt.Sprintf("check crashed: %v", p)}
		}
	}()
	err := fn(c)
	if err == nil {
		return Result{Rule: rule, Status: SafetyOK}
	}
	var pe safetyPauseErr
	if errors.As(err, &pe) {
		return Result{Rule: rule, Status: SafetyPause, Message: pe.msg}
	}
	return Result{Rule: rule, Status: SafetyRefuse, Message: err.Error()}
}

// SafetyAbortErr returns an error naming the first refused rule, or nil when no rule refuses.
// Pauses do not count: use SafetyPauses for them.
func SafetyAbortErr(results []Result) error {
	for _, r := range results {
		if r.Status == SafetyRefuse {
			return fmt.Errorf("%s refused: %s", r.Rule, r.Message)
		}
	}
	return nil
}

// SafetyPauses returns the paused results (S-GO-10, S-GO-11).
func SafetyPauses(results []Result) []Result {
	var out []Result
	for _, r := range results {
		if r.Status == SafetyPause {
			out = append(out, r)
		}
	}
	return out
}

// safetyWholeLeafRE is a top-level folder of the churned whole-drive source (churn.go: Client_###, and the Clients,
// Large and Late folders of the monthly large file and the late edits).
var safetyWholeLeafRE = regexp.MustCompile(`^(Client_[0-9]{3}|Clients|Large|Late)$`)
