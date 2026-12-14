package setup

// The checks of the install wizard and the dashboard's "Check Now" and "Send Test Email" (2.1 plan section 4,
// scope C). One core, two callers: `aam check` (cli/cmd_check.go, called by the wizard) builds a CheckInput from
// the answers file and the dashboard builds one from the stored config and secrets.
//
// Rules:
//   - A check writes no config, no database, no secret, no service and no setting. Its only outside effects are
//     the test itself: one mail, one test file written and deleted (NAS share, cloud prefix), one wake packet,
//     and, only when the caller says so, one NAS shutdown.
//   - Every group can be left out ("not tested"); a group that cannot run for lack of a setting is NOT_TESTED,
//     never FAIL.
//   - The NAS shutdown runs only for the group nas-shutdown with AllowShutdown set. No other group reaches it.
//   - A failed check never stops an install (P197): the caller decides what to do with a FAIL.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"aam/internal/applog"
	"aam/internal/clockcheck"
	"aam/internal/cloud"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/target"
	"aam/internal/mail"
	"aam/internal/nas"
	"aam/internal/winsys"
)

// CheckState is the result word of one check line.
type CheckState string

const (
	CheckPass      CheckState = "PASS"
	CheckWarn      CheckState = "WARN"
	CheckFail      CheckState = "FAIL"
	CheckNotTested CheckState = "NOT_TESTED" // skipped, not chosen, or not configured; one token, no space
)

// The check groups (plan 4.1).
const (
	GroupPreinstall  = "preinstall"
	GroupMail        = "mail"
	GroupNAS         = "nas"
	GroupWolSend     = "wol-send"
	GroupNASReach    = "nas-reach"
	GroupNASShutdown = "nas-shutdown"
	GroupGCS         = "gcs"
)

// CheckGroups lists every group in the order a full run takes them. DefaultCheckGroups is the set a call without
// a group runs: the shutdown test, the wake test and its polling step are never part of it.
var (
	CheckGroups        = []string{GroupPreinstall, GroupMail, GroupNAS, GroupWolSend, GroupNASReach, GroupNASShutdown, GroupGCS}
	DefaultCheckGroups = []string{GroupPreinstall, GroupMail, GroupNAS, GroupGCS}
)

// CheckResult is one line of a check: a stable id, the state, the message in plain words and the one-line fix
// ("" when there is nothing to do).
type CheckResult struct {
	ID      string
	State   CheckState
	Message string
	Fix     string
}

// FormatCheckLine is the line `aam check` prints: id, state, message and fix, separated by one tab each. A tab or
// a line break inside a field is turned into a space, so a line always has exactly four fields.
func FormatCheckLine(r CheckResult) string {
	clean := func(s string) string {
		return strings.Join(strings.Fields(strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(s)), " ")
	}
	return clean(r.ID) + "\t" + string(r.State) + "\t" + clean(r.Message) + "\t" + clean(r.Fix)
}

// CheckSecrets are the secrets the checks use: typed in the wizard, or read from the secrets store by the
// dashboard. Empty means not given.
type CheckSecrets struct {
	SMTPPassword string
	NASPassword  string
	GCSKeyJSON   string
}

// CheckInput is what the checks read. Cfg is the effective configuration (answers merged into the existing or
// default config).
type CheckInput struct {
	Cfg     config.Config
	Secrets CheckSecrets
	// Upgrade is the upgrade form of preinstall: the dashboard port is held by AAM itself, so it is not tested.
	Upgrade bool
	// AllowShutdown is the explicit opt-in of the NAS shutdown test (the tick box and `--i-know-it-shuts-down`).
	AllowShutdown bool
}

// CheckDeps are the side effects of the checks; a nil field gets the production one.
type CheckDeps struct {
	// Probe carries the NAS, canary and cloud seams of the install probes (Dial, WNet, RunTool, FS, RcloneExe,
	// Proxy ...). Its SaveSecret is never set here, so nothing is stored.
	Probe ProbeDeps

	IsElevated  func() bool
	OSVersion   func() string
	DiskFree    func(path string) (int64, error)
	LongPaths   func() (bool, error)
	VSSStart    func() (string, error) // start type of the VSS service ("disabled", "manual", ...); error = missing
	ListenFree  func(port int) (bool, error)
	Clock       func(ctx context.Context) clockcheck.Result
	SendMail    func(ctx context.Context, s mail.Settings, password string, m mail.Mail) mail.Result
	SendUDP     func(addr string, payload []byte) error
	SystemDrive string
	WindowsUser string
	// Scratch makes the scratch folder of the cloud test and the function that removes it again.
	Scratch func() (dir string, cleanup func(), err error)
}

// Limits of the free-space row (plan 4.3).
const (
	checkDiskWarnBytes = 2 << 30
	checkDiskFailBytes = 500 << 20
	checkMailTimeout   = 15 * time.Second
	checkShutdownLimit = 60 * time.Second
	shutdownAccepted   = 1190 // exit of shutdown.exe when a shutdown is already pending: accepted (as nas)
)

func (d CheckDeps) withDefaults() CheckDeps {
	if d.Probe.Log == nil {
		d.Probe.Log = applog.Discard() // the probes log nothing to stderr
	}
	d.Probe = d.Probe.withDefaults()
	d.Probe.SaveSecret = nil // a check never stores a secret
	if d.IsElevated == nil {
		d.IsElevated = winsys.IsElevated
	}
	if d.OSVersion == nil {
		d.OSVersion = winsys.OSVersion
	}
	if d.DiskFree == nil {
		d.DiskFree = winsys.DiskFreeBytes
	}
	if d.LongPaths == nil {
		d.LongPaths = winsys.LongPathsEnabled
	}
	if d.VSSStart == nil {
		d.VSSStart = func() (string, error) {
			c, err := winsys.QueryServiceConfig("VSS")
			return c.StartType, err
		}
	}
	if d.ListenFree == nil {
		d.ListenFree = listenFree
	}
	if d.SendMail == nil {
		d.SendMail = func(ctx context.Context, s mail.Settings, pw string, m mail.Mail) mail.Result {
			return mail.SendWith(ctx, s, pw, m, mail.Options{Attempts: 1, Timeout: checkMailTimeout})
		}
	}
	if d.SendUDP == nil {
		d.SendUDP = sendUDP
	}
	if d.SystemDrive == "" {
		d.SystemDrive = os.Getenv("SystemDrive")
		if d.SystemDrive == "" {
			d.SystemDrive = "C:"
		}
	}
	if d.Scratch == nil {
		d.Scratch = func() (string, func(), error) {
			dir, err := os.MkdirTemp("", "aam-check-*")
			if err != nil {
				return "", nil, err
			}
			return dir, func() { _ = os.RemoveAll(dir) }, nil
		}
	}
	return d
}

func listenFree(port int) (bool, error) {
	l, err := net.Listen("tcp", net.JoinHostPort("", strconv.Itoa(port)))
	if err != nil {
		return false, err
	}
	_ = l.Close()
	return true, nil
}

func sendUDP(addr string, payload []byte) error {
	raddr, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return err
	}
	conn, err := net.DialUDP("udp4", nil, raddr)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_, err = conn.Write(payload)
	return err
}

// RunChecks runs the groups in the order given and returns every line. An unknown group is one FAIL line named
// after it (the CLI refuses unknown groups before it gets here).
func RunChecks(ctx context.Context, d CheckDeps, groups []string, in CheckInput) []CheckResult {
	d = d.withDefaults()
	var out []CheckResult
	for _, g := range groups {
		out = append(out, runCheckGroup(ctx, d, g, in)...)
	}
	return out
}

func runCheckGroup(ctx context.Context, d CheckDeps, group string, in CheckInput) []CheckResult {
	switch group {
	case GroupPreinstall:
		return checkPreinstall(ctx, d, in)
	case GroupMail:
		return []CheckResult{checkMail(ctx, d, in)}
	case GroupNAS:
		return []CheckResult{checkNAS(ctx, d, in)}
	case GroupWolSend:
		return []CheckResult{checkWolSend(ctx, d, in)}
	case GroupNASReach:
		return []CheckResult{checkNASReach(ctx, d, in)}
	case GroupNASShutdown:
		return []CheckResult{checkNASShutdown(ctx, d, in)}
	case GroupGCS:
		return []CheckResult{checkGCS(ctx, d, in)}
	}
	return []CheckResult{{ID: group, State: CheckFail, Message: "AAM Backup does not know the check group " + group}}
}

func chk(id string, st CheckState, fix, format string, a ...any) CheckResult {
	return CheckResult{ID: id, State: st, Message: fmt.Sprintf(format, a...), Fix: fix}
}

// ---- preinstall -------------------------------------------------------------------------------------------

func checkPreinstall(ctx context.Context, d CheckDeps, in CheckInput) []CheckResult {
	return []CheckResult{
		checkAdmin(d),
		checkWindows(d),
		checkDisk(d),
		checkPort(d, in),
		checkSource(in),
		checkClockRow(ctx, d),
		checkLongPaths(d),
		checkVSS(d),
	}
}

func checkAdmin(d CheckDeps) CheckResult {
	if d.IsElevated() {
		return chk("admin", CheckPass, "", "AAM Backup runs with administrator rights")
	}
	return chk("admin", CheckFail, "Close the setup. Start it again with Run as administrator.", "Setup does not run with administrator rights")
}

// checkWindows needs Windows 10 or Server 2016 (version 10.0) or later, 64-bit.
func checkWindows(d CheckDeps) CheckResult {
	const fix = "AAM Backup needs Windows Server 2016 or Windows 10 (64-bit), or a newer version."
	v := d.OSVersion()
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return chk("windows", CheckFail, fix, "%s is not 64-bit", v)
	}
	fields := strings.Fields(v)
	major := 0
	if len(fields) > 0 {
		parts := strings.Split(fields[len(fields)-1], ".")
		major, _ = strconv.Atoi(parts[0])
	}
	if major < 10 {
		return chk("windows", CheckFail, fix, "%s is too old for AAM Backup", v)
	}
	return chk("windows", CheckPass, "", "%s", v)
}

func checkDisk(d CheckDeps) CheckResult {
	fix := fmt.Sprintf("Make free space on drive %s. Then press Check again.", d.SystemDrive)
	free, err := d.DiskFree(d.SystemDrive + `\`)
	if err != nil || free < 0 {
		return chk("disk", CheckWarn, "", "AAM Backup could not read the free space on %s", d.SystemDrive)
	}
	mb := free >> 20
	switch {
	case free < checkDiskFailBytes:
		return chk("disk", CheckFail, fix, "Only %d MB free on %s", mb, d.SystemDrive)
	case free < checkDiskWarnBytes:
		return chk("disk", CheckWarn, fix, "Only %d MB free on %s (2 GB or more is better)", mb, d.SystemDrive)
	}
	return chk("disk", CheckPass, "", "%d MB free on %s", mb, d.SystemDrive)
}

func checkPort(d CheckDeps, in CheckInput) CheckResult {
	_, port, err := FirewallName(in.Cfg.Dashboard.Listen)
	if err != nil {
		return chk("port", CheckFail, "Go back to Dashboard logins. Choose a port from 1024 to 65535.", "The dashboard address %q is not correct", in.Cfg.Dashboard.Listen)
	}
	if in.Upgrade {
		return chk("port", CheckNotTested, "", "This is an upgrade. AAM Backup itself uses port %d", port)
	}
	ok, listenErr := d.ListenFree(port)
	if listenErr != nil {
		// The system error text is for programmers: it goes to the log, and the person gets the plain sentence.
		d.Probe.Log.Warn("dashboard port check failed", "port", port, "err", listenErr.Error())
	}
	if !ok {
		return chk("port", CheckFail, "Go back to Dashboard logins. Choose another port, or stop the program that uses this port.",
			"Port %d is used by another program", port)
	}
	return chk("port", CheckPass, "", "Port %d is free", port)
}

func checkSource(in CheckInput) CheckResult {
	const fix = "Go back to Source folder. Choose the folder that holds the data."
	p := in.Cfg.Source.Path
	if strings.TrimSpace(p) == "" {
		return chk("source", CheckFail, fix, "You did not choose a source folder")
	}
	fi, err := os.Stat(p)
	switch {
	case err != nil:
		return chk("source", CheckFail, fix, "The folder %s does not exist", p)
	case !fi.IsDir():
		return chk("source", CheckFail, fix, "%s is a file, not a folder", p)
	}
	if entries, err := os.ReadDir(p); err == nil && len(entries) == 0 {
		return chk("source", CheckWarn, "Check that this is the folder that holds the data.", "The folder %s is empty", p)
	}
	return chk("source", CheckPass, "", "The folder %s exists", p)
}

func checkClockRow(ctx context.Context, d CheckDeps) CheckResult {
	if d.Clock == nil {
		return chk("clock", CheckNotTested, "", "AAM Backup did not run the clock check")
	}
	const fix = "Correct the Windows clock. Then press Check again."
	res := d.Clock(ctx)
	switch res.Kind {
	case clockcheck.KindOK:
		return chk("clock", CheckPass, "", "The clock agrees with internet time")
	case clockcheck.KindSkewed:
		return chk("clock", CheckFail, fix, "The clock is %s different from internet time", skewText(res.SkewS))
	case clockcheck.KindOff:
		return chk("clock", CheckWarn, fix, "The clock is %s different from internet time", skewText(res.SkewS))
	}
	return chk("clock", CheckWarn, "Connect the main server to the internet, or check the proxy setting. Then press Check again.",
		"AAM Backup could not read the internet time")
}

func skewText(s int64) string {
	if s < 0 {
		s = -s
	}
	if s >= 3600 {
		return fmt.Sprintf("%d h %d min", s/3600, (s%3600)/60)
	}
	return fmt.Sprintf("%d min", s/60)
}

func checkLongPaths(d CheckDeps) CheckResult {
	on, err := d.LongPaths()
	switch {
	case err != nil:
		return chk("longpaths", CheckWarn, "Setup turns on long paths. You do not need to do anything.", "AAM Backup could not read the long paths setting")
	case !on:
		return chk("longpaths", CheckWarn, "Setup turns on long paths. You do not need to do anything.", "Long paths are turned off")
	}
	return chk("longpaths", CheckPass, "", "Long paths are turned on")
}

func checkVSS(d CheckDeps) CheckResult {
	const fix = "Open Services. Set Volume Shadow Copy to Manual. Then press Check again."
	st, err := d.VSSStart()
	switch {
	case err != nil:
		return chk("vss", CheckFail, fix, "The Volume Shadow Copy service is missing")
	case strings.EqualFold(st, "disabled"):
		return chk("vss", CheckFail, fix, "The Volume Shadow Copy service is disabled")
	}
	return chk("vss", CheckPass, "", "The Volume Shadow Copy service is present")
}

// ---- mail -------------------------------------------------------------------------------------------------

func checkMail(ctx context.Context, d CheckDeps, in CheckInput) CheckResult {
	n := in.Cfg.Notifications
	if n.SMTPHost == "" {
		return chk("mail", CheckNotTested, "", "No email server is set")
	}
	to := n.Alerts
	if len(to) == 0 {
		to = n.Reports
	}
	if len(to) == 0 {
		return chk("mail", CheckNotTested, "Type at least one alert email address.", "No alert email address is set")
	}
	if in.Secrets.SMTPPassword == "" {
		return chk("mail", CheckNotTested, "Type the email password (for Gmail, an app password).", "No email password is given")
	}
	s := mail.Settings{Host: n.SMTPHost, Port: n.SMTPPort, Username: n.SMTPUsername, Sender: n.Sender}
	m := mail.Mail{
		To:      to,
		Subject: "AAM Backup test email",
		Text:    "This is a test email from the AAM Backup setup. If you can read it, email alerts reach you.",
	}
	res := d.SendMail(ctx, s, in.Secrets.SMTPPassword, m)
	if res.Outcome == mail.SENT {
		return chk("mail", CheckPass, "Check that the email arrived.", "SENT to %s", countOf(len(to), "email address", "email addresses"))
	}
	msg, fix := mailFault(s, res)
	return chk("mail", CheckFail, fix, "%s", msg)
}

// mailFault says in plain words why an email was not sent (plan 4.5). The server's own text is used to tell the
// causes apart and is never repeated, so no secret in it can reach the output.
func mailFault(s mail.Settings, res mail.Result) (msg, fix string) {
	e := strings.ToLower(res.Err)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(e, w) {
				return true
			}
		}
		return false
	}
	switch {
	case res.AuthRejected || res.SMTPCode == 535 || res.SMTPCode == 534 || has("authentication", "auth failed", "username and password"):
		return "The email server did not accept the login.",
			"For Gmail, use a 16-letter app password. Do not use the account password. Find it in your Google account under Security, App passwords."
	case has("no such host", "lookup ", "server misbehaving"):
		return fmt.Sprintf("AAM Backup did not find the email server %s.", s.Host),
			"Check the spelling and the internet connection."
	case has("x509", "certificate", "tls", "starttls", "handshake"):
		return "The email server does not offer a secure connection on this port.",
			"Use port 587 (STARTTLS) or port 465 (TLS)."
	case has("sender", "from address", "not owned", "send as") || res.SMTPCode == 553 || res.SMTPCode == 550:
		return fmt.Sprintf("The email server does not let %s send email as %s.", s.Username, s.Sender),
			"Use the same address for both."
	case has("refused", "timeout", "timed out", "unreachable", "connect", "no route", "i/o"):
		return fmt.Sprintf("No answer from %s on port %d.", s.Host, s.Port),
			"A firewall or the internet provider can block it. Try port 587 or port 465."
	}
	return fmt.Sprintf("AAM Backup did not send the email (%s).", res.Outcome), "Check the email settings and the internet connection."
}

// ---- NAS --------------------------------------------------------------------------------------------------

// nasTarget builds the probe's view of the NAS in the input, or a NOT_TESTED line when there is none.
func nasOf(d CheckDeps, id string, in CheckInput) (*config.NAS, *nas.SMB, *CheckResult) {
	n := in.Cfg.NAS
	if n == nil || strings.TrimSpace(n.Path) == "" {
		r := chk(id, CheckNotTested, "", "No NAS is set")
		return nil, nil, &r
	}
	s, err := d.Probe.nasTarget(n.Path, "", nil)
	if err != nil {
		r := chk(id, CheckFail, `Type the path in this form: \\server\share\folder.`, "The NAS path %s is not correct", n.Path)
		return nil, nil, &r
	}
	return n, s, nil
}

func checkNAS(ctx context.Context, d CheckDeps, in CheckInput) CheckResult {
	n, s, skip := nasOf(d, "nas", in)
	if skip != nil {
		return *skip
	}
	host := s.Host()
	if local, err := nasHostIsLocal(ctx, d.Probe, host); err == nil && local {
		return chk("nas", CheckFail, "Choose a folder on another computer, not on the main server.", "This path is on the main server. The backup must go to another computer")
	}
	var secret nasSecretGetter
	if n.Username != "" {
		if in.Secrets.NASPassword == "" {
			return chk("nas", CheckNotTested, "Type the NAS password.", "No NAS password is given")
		}
		secret = probeSecret(in.Secrets.NASPassword)
	}
	if err := nasConnect(ctx, d.Probe, n.Path, n.Username, secret); err != nil {
		msg, fix := nasFault(err, host, n.Path)
		if ProbeFaultCode(err) == faults.CodeNAS01 && n.WOL.Enabled {
			// A Wake-on-LAN NAS sleeps in the day. "Check Now" connects without waking it, so this is no failure.
			return chk("nas", CheckWarn, "This is normal when the NAS is asleep. The next backup turns on the NAS (Wake-on-LAN). If the NAS name is wrong, correct it.",
				"AAM Backup did not find the NAS %s. The NAS can be asleep.", host)
		}
		return chk("nas", CheckFail, fix, "%s", msg)
	}
	cres := RunNASCanary(d.Probe, n.Path)
	switch {
	case cres.Fault == faults.CodeNAS03:
		return chk("nas", CheckFail, "Give this user Modify rights on the NAS folder.",
			"The login works, but this user cannot write to %s", n.Path)
	case cres.Fault != "":
		return chk("nas", CheckFail, "Check the share path and that the folder exists.",
			"The login works, but AAM Backup could not write and read a test file in %s", n.Path)
	case cres.Leftover != "":
		return chk("nas", CheckWarn, "Delete that file from the NAS folder by hand.",
			"The login works, but AAM Backup could not delete the test file %s", cres.Leftover)
	}
	if n.Username == "" && d.WindowsUser != "" {
		// Only when the user is known (the install wizard): the dashboard has no Windows user to name.
		return chk("nas", CheckWarn, "Type the NAS user name and password to test the login that the backup uses.",
			"AAM Backup tested the NAS as %s. AAM Backup runs as Local System, so setup tests again after the install", d.WindowsUser)
	}
	return chk("nas", CheckPass, "", "Login accepted. Test file written and removed")
}

// nasSecretGetter is nas.SecretGetter without the import of its name at every use.
type nasSecretGetter = nas.SecretGetter

// nasFault turns the fault of a failed connect into plain words (plan 4.5).
func nasFault(err error, host, path string) (msg, fix string) {
	code := ProbeFaultCode(err)
	detail := ""
	var fe *target.FaultError
	if errors.As(err, &fe) {
		detail = fe.Detail
	}
	switch code {
	case faults.CodeNAS03:
		return "The NAS did not accept the user name or password.", `Try this form: NASNAME\user.`
	case faults.CodeNAS04:
		return "Windows is already connected to this NAS with another user.",
			"Close the open folders on the NAS, or restart the main server. Then test again."
	case faults.CodeNAS01:
		return fmt.Sprintf("AAM Backup did not find the NAS %s on the network.", host),
			"Check the NAS name. Make sure the NAS is turned on. Check the cable."
	}
	if strings.Contains(detail, "WNet error 67") || strings.Contains(detail, "WNet error 66") {
		return fmt.Sprintf("The NAS answers, but has no share named %s.", shareOf(path)),
			"Check the share name on the NAS."
	}
	return "The NAS could not be reached with this login.", "Check the NAS name, the share and the user name."
}

func shareOf(path string) string {
	parts := strings.Split(strings.TrimLeft(path, `\`), `\`)
	if len(parts) > 1 {
		return parts[1]
	}
	return path
}

// checkWolSend sends the wake packet, but only when the NAS is down: one dial of port 445 first. It does not
// wait; the caller then asks nas-reach every few seconds (plan 4.4).
func checkWolSend(ctx context.Context, d CheckDeps, in CheckInput) CheckResult {
	n, s, skip := nasOf(d, "wol_send", in)
	if skip != nil {
		return *skip
	}
	if !n.WOL.Enabled || n.WOL.MAC == "" || n.WOL.Broadcast == "" {
		return chk("wol_send", CheckNotTested, "", "Wake-on-LAN is not set (MAC and broadcast address)")
	}
	if reach(ctx, d, s.Host()) {
		return chk("wol_send", CheckWarn, "Turn off the NAS and test again, or skip this test.",
			"The NAS is already on, so this test cannot show that Wake-on-LAN works")
	}
	pkt, err := nas.MagicPacket(n.WOL.MAC)
	if err != nil {
		return chk("wol_send", CheckFail, "Type the MAC address in this form: XX:XX:XX:XX:XX:XX.", "The MAC address is not correct")
	}
	dest := net.JoinHostPort(n.WOL.Broadcast, "9")
	sent := 0
	for i := 0; i < 3; i++ {
		if d.SendUDP(dest, pkt) == nil {
			sent++
		}
	}
	if sent == 0 {
		return chk("wol_send", CheckFail, "Check the broadcast address and the network card.", "AAM Backup could not send the wake-up message")
	}
	return chk("wol_send", CheckPass, "Ask nas-reach every 5 seconds for up to 3 minutes.", "Wake-up message sent to %s", n.WOL.Broadcast)
}

// checkNASReach is one 5-second dial of port 445. PASS means the NAS answers, FAIL that it does not (yet).
func checkNASReach(ctx context.Context, d CheckDeps, in CheckInput) CheckResult {
	_, s, skip := nasOf(d, "nas_reach", in)
	if skip != nil {
		return *skip
	}
	if reach(ctx, d, s.Host()) {
		return chk("nas_reach", CheckPass, "", "The NAS answers on port 445")
	}
	return chk("nas_reach", CheckFail, "", "The NAS does not answer on port 445")
}

func reach(ctx context.Context, d CheckDeps, host string) bool {
	dctx, cancel := context.WithTimeout(ctx, probeDialTimeout)
	defer cancel()
	conn, err := d.Probe.Dial(dctx, "tcp", net.JoinHostPort(host, "445"))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// checkNASShutdown really shuts the NAS down. It runs only with AllowShutdown, never for a host that is this
// machine or cannot be checked, and no other group calls it.
func checkNASShutdown(ctx context.Context, d CheckDeps, in CheckInput) CheckResult {
	if !in.AllowShutdown {
		return chk("nas_shutdown", CheckNotTested, "", "You did not choose this test. This test really turns off the NAS")
	}
	n, s, skip := nasOf(d, "nas_shutdown", in)
	if skip != nil {
		return *skip
	}
	host := s.Host()
	local, err := nasHostIsLocal(ctx, d.Probe, host)
	if err != nil {
		return chk("nas_shutdown", CheckNotTested, "", "AAM Backup could not check the NAS name, so AAM Backup did not turn off the NAS")
	}
	if local {
		return chk("nas_shutdown", CheckFail, "Choose a folder on another computer, not on the main server.", "This path is on the main server. AAM Backup did not turn off anything")
	}
	var secret nasSecretGetter
	if n.Username != "" {
		if in.Secrets.NASPassword == "" {
			return chk("nas_shutdown", CheckNotTested, "Type the NAS password.", "No NAS password is given")
		}
		secret = probeSecret(in.Secrets.NASPassword)
	}
	if err := nasConnect(ctx, d.Probe, n.Path, n.Username, secret); err != nil {
		msg, fix := nasFault(err, host, n.Path)
		return chk("nas_shutdown", CheckFail, fix, "%s AAM Backup did not turn off the NAS", msg)
	}
	res := d.Probe.RunTool(ctx, "shutdown", nas.ShutdownArgs(host), checkShutdownLimit)
	if res.SpawnErr == nil && !res.TimedOut && (res.Exit == 0 || res.Exit == shutdownAccepted) {
		return chk("nas_shutdown", CheckPass, "Ask nas-reach until it stops answering (up to 3 minutes).",
			"The NAS accepted the turn-off command. The NAS turns off in about a minute")
	}
	return chk("nas_shutdown", CheckFail, "This user needs the right to turn off the NAS from another computer. \"Turn off the NAS after the backup\" stays off.",
		"The NAS did not accept the turn-off command")
}

// ---- cloud ------------------------------------------------------------------------------------------------

type gcsKey string

func (k gcsKey) Get(name string) (string, error) {
	if name != "gcs_key_json" {
		return "", fmt.Errorf("check: no secret %q", name)
	}
	return string(k), nil
}

func checkGCS(ctx context.Context, d CheckDeps, in CheckInput) CheckResult {
	c := in.Cfg.Cloud
	if strings.TrimSpace(c.Bucket) == "" {
		return chk("gcs", CheckNotTested, "", "No cloud storage name is set")
	}
	if strings.TrimSpace(in.Secrets.GCSKeyJSON) == "" {
		return chk("gcs", CheckNotTested, "Choose the Google Cloud key file.", "No cloud key is given")
	}
	g := cloud.New(cloud.Options{
		Bucket: c.Bucket, Prefix: c.Prefix, SourceMode: in.Cfg.Source.Mode, Secrets: gcsKey(in.Secrets.GCSKeyJSON), Log: d.Probe.Log,
	})
	scratch, cleanup, err := d.Scratch()
	if err != nil {
		return chk("gcs", CheckNotTested, "", "AAM Backup could not make a temporary folder for the cloud test")
	}
	if cleanup != nil {
		defer cleanup()
	}
	pd := d.Probe
	if pd.Proxy == "" {
		pd.Proxy = in.Cfg.Network.Proxy
	}
	res := RunGCSProbe(ctx, pd, g, scratch)
	if res.Fault != "" {
		msg, fix := gcsFault(res.Fault, c.Bucket, pd.RcloneExe)
		return chk("gcs", CheckFail, fix, "%s", msg)
	}
	if res.Warn != "" {
		return chk("gcs", CheckWarn, "Delete the test file from the cloud storage by hand.",
			"The key file is good. AAM Backup found the cloud storage. AAM Backup wrote a test file but could not delete it")
	}
	return chk("gcs", CheckPass, "", "The key file is good. AAM Backup found the cloud storage. AAM Backup wrote and deleted a test file")
}

// gcsFault turns a cloud probe fault into plain words (plan 4.5).
func gcsFault(code, bucket, rcloneExe string) (msg, fix string) {
	switch code {
	case faults.CodeCLD04:
		return "This is not a Google service account key file (JSON).", "Download the key again from the Google Cloud console."
	case faults.CodeCLD03:
		return "Google did not accept the key. The key can be deleted or turned off.", "Make a new key for the service account."
	case faults.CodeCLD06:
		return fmt.Sprintf("AAM Backup did not find the cloud storage %s.", bucket), "Check the spelling. A cloud storage name has no spaces and no capital letters."
	case faults.CodeCLD05:
		return fmt.Sprintf("The key works, but it cannot write to %s.", bucket),
			"Give the service account the role Storage Object Admin on the cloud storage."
	case faults.CodeCLD07:
		return "Google Cloud did not accept the request (account or quota).", "Check the Google Cloud account and its billing."
	case faults.CodeTOOL03:
		return fmt.Sprintf("AAM Backup could not start the copy tool %s.", filepath.Base(rcloneExe)), "Reinstall AAM Backup."
	}
	return "AAM Backup could not connect to Google Cloud.", "Check the internet connection and the proxy setting."
}

// ---- building the input -----------------------------------------------------------------------------------

// CheckInputFromAnswers builds the input of a check from the wizard's answers file (raw JSON) and the config at
// configPath (the existing config.toml, or none on a first install). It reads and changes no file: the answers
// file is not shredded (ReadAnswers does that, the install does), and gcs_key_file is only read. Secrets the
// answers leave out are taken from stored, when given (an upgrade or a re-run).
func CheckInputFromAnswers(raw []byte, configPath string, stored func(name string) (string, error)) (CheckInput, error) {
	ans, err := ParseAnswers(raw)
	if err != nil {
		return CheckInput{}, err
	}
	if err := ans.LoadKeyFile(); err != nil {
		return CheckInput{}, err
	}
	base, first, err := LoadBase(configPath)
	if err != nil {
		return CheckInput{}, err
	}
	if first {
		if err := ans.CheckFirstInstall(); err != nil {
			return CheckInput{}, err
		}
	}
	cfg, err := ans.Apply(base)
	if err != nil {
		return CheckInput{}, err
	}
	in := CheckInput{Cfg: cfg, Upgrade: !first,
		Secrets: CheckSecrets{SMTPPassword: ans.SMTPPassword, NASPassword: ans.NASPassword, GCSKeyJSON: ans.GCSKeyJSON}}
	in.fillStored(stored)
	return in, nil
}

// CheckInputFromConfig is the input of a check of an installed program: its config and its stored secrets.
func CheckInputFromConfig(cfg config.Config, stored func(name string) (string, error)) CheckInput {
	in := CheckInput{Cfg: cfg, Upgrade: true}
	in.fillStored(stored)
	return in
}

// fillStored fills the secrets that are still empty from the store. A read error leaves one empty.
func (in *CheckInput) fillStored(stored func(name string) (string, error)) {
	if stored == nil {
		return
	}
	get := func(dst *string, name string) {
		if *dst == "" {
			if v, err := stored(name); err == nil {
				*dst = v
			}
		}
	}
	get(&in.Secrets.SMTPPassword, "smtp_password")
	get(&in.Secrets.NASPassword, probeSecretNAS)
	get(&in.Secrets.GCSKeyJSON, "gcs_key_json")
}

// countOf is "1 email address" or "3 email addresses".
func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
