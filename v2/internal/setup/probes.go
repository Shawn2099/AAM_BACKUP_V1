package setup

// NAS and shutdown probes of the install (spec 20 s6.9 steps 1-5, 7; M3-C19), run by RunProbes
// together with the write canary (probes_canary.go) and the GCS auth probe (probes_canary.go).
//
// Safety (owner rule: this PC is never powered off by a probe): the only shutdown.exe argv
// sent here is the abort form `/m \\host /a`. A host that is this machine is refused before the
// tool runs, and a host that cannot be resolved fails closed. No Wake-on-LAN packet is sent:
// the NAS is contacted with nas.Prepare(NoWake), which only checks port 445.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"time"

	"aam/internal/cloud"
	"aam/internal/core/faults"
	"aam/internal/core/target"
	"aam/internal/nas"
	"aam/internal/winsys"
)

// probeSecretNAS is the secrets-store name of the NAS password (spec 12 s6.4).
const probeSecretNAS = "nas_password"

// probeShutdownLimit bounds the abort probe (PROPOSED: the spec gives no number; nas uses 120 s for the real shutdown).
const probeShutdownLimit = 60 * time.Second

// probeDialTimeout bounds the port 445 check (the same 5 s as the nas target, spec 12 s6.2).
const probeDialTimeout = 5 * time.Second

// Operator-facing texts. They name no credential and no stderr text.
const (
	probeWoLOff  = "Wake-on-LAN is off. To turn it on, type the MAC address in Settings."
	probeStayOn  = "This NAS cannot be shut down remotely. It stays on."
	probeNeedsNU = "Give a NAS user and password in the install wizard. Then run the install again."
)

// Win32 codes of the abort probe `shutdown /m \\host /a` (spec 20 s6.9 step 4).
const (
	shutdownAbortAccepted = 1116 // ERROR_NO_SHUTDOWN_IN_PROGRESS: the remote shutdown service is reachable and accepts the identity
	shutdownAccessDenied  = 5
	shutdownPathNotFound  = 53
	shutdownRPCUnavail    = 1722
)

// ErrShutdownLocalHost is returned by ProbeShutdownRefused when the NAS host is this machine.
// The probe does not run the shutdown tool in that case.
var ErrShutdownLocalHost = errors.New("setup: shutdown test refused, the NAS host is the main server")

// ProbeDeps holds every side effect of the probes; tests inject fakes. A nil field gets the
// production implementation (see withDefaults).
type ProbeDeps struct {
	Now          func() time.Time
	Dial         func(ctx context.Context, network, addr string) (net.Conn, error)
	WNet         winsys.WNet
	ARP          winsys.ARP
	RunTool      func(ctx context.Context, name string, args []string, limit time.Duration) winsys.ToolResult
	LookupIP     func(ctx context.Context, host string) ([]net.IP, error)
	LocalCIDRs   func() ([]string, error) // this machine's IPv4 addresses as host CIDRs, e.g. "192.168.1.20/24"
	ComputerName string
	FS           CanaryFS
	RcloneExe    string
	Proxy        string // config network.proxy for the cloud canary's rclone ("" = direct)
	SaveSecret   func(name, value string) error
	Log          *slog.Logger
}

// ProbeInput is what the probes read from the answers and config (spec 20 s6.9).
type ProbeInput struct {
	NASEnabled          bool
	NASPath             string // nas.path, \\host\share\folder
	NASUser             string // answers nas_username ("" = not given)
	NASPassword         string // answers nas_password; never written to the report
	WoLMAC              string // nas.wol.mac already set ("" = resolve by ARP)
	ShutdownAfterBackup bool   // answered nas.shutdown_after_backup
	GCS                 *cloud.GCS
	ScratchDir          string
}

// ProbeReport is the outcome of RunProbes.
type ProbeReport struct {
	Exit                int // 1 when a required probe failed (SET-072, SET-112, SET-116), else 0
	NASOff              bool
	NASUsername         string // nas.username to store ("" = service identity)
	NASPasswordStored   bool
	NeedsNASUser        bool
	NASFault            string
	WoLEnabled          bool
	WoLMAC              string
	WoLBroadcast        string
	ShutdownAfterBackup bool
	Canary              CanaryResult
	GCS                 GCSProbeResult
	CloudFailed         bool // cloud target must not be enqueued in step 8 (SET-116)
	Warnings            []string
	Report              string
}

// RunProbes runs the NAS probes (identity, ARP, shutdown, canary) and the GCS probe.
// The NAS leg runs only when in.NASEnabled; the GCS probe runs only when in.GCS is set.
func RunProbes(ctx context.Context, d ProbeDeps, in ProbeInput) ProbeReport {
	d = d.withDefaults()
	r := ProbeReport{WoLMAC: in.WoLMAC, ShutdownAfterBackup: in.ShutdownAfterBackup}
	if in.NASEnabled {
		probeNAS(ctx, d, in, &r)
	}
	if in.GCS != nil {
		r.GCS = RunGCSProbe(ctx, d, in.GCS, in.ScratchDir)
		if r.GCS.Fault != "" {
			r.CloudFailed = true
			title := ""
			if f, ok := faults.Lookup(r.GCS.Fault); ok {
				title = f.Title
			}
			r.fail(fmt.Sprintf("%s: %s. AAM Backup cannot use the cloud. Fix the Google Cloud key or the cloud storage name. Then run the install again.", r.GCS.Fault, title))
		}
		if r.GCS.Warn != "" {
			r.warn(r.GCS.Warn)
		}
	}
	d.Log.Info("setup_probes", "exit", r.Exit, "nas_off", r.NASOff, "cloud_failed", r.CloudFailed, "nas_fault", r.NASFault)
	return r
}

// probeNAS runs steps 1, 3, 4 and 5 of spec 20 s6.9 in that order. The identity decides whether
// the rest can run: a refused identity without a NAS user stops the NAS leg with exit 1.
func probeNAS(ctx context.Context, d ProbeDeps, in ProbeInput, r *ProbeReport) {
	s, err := d.nasTarget(in.NASPath, "", nil)
	if err != nil {
		r.NASFault = faults.CodeNAS07
		r.warn(fmt.Sprintf("%s: AAM Backup could not read the NAS path (%v). AAM Backup did not do the NAS checks.", faults.CodeNAS07, err))
		return
	}
	host := s.Host()

	// Step 1: the service identity (empty user) first. Success keeps nas.username empty.
	err = nasConnect(ctx, d, in.NASPath, "", nil)
	switch code := faultCode(err); {
	case err == nil:
		if in.NASUser != "" {
			r.info("The NAS accepts the identity of AAM Backup. Setup wrote the NAS user that you typed to config.toml anyway.")
		} else {
			r.info("The NAS accepts the identity of AAM Backup. nas.username stays empty.")
		}
	case code == faults.CodeNAS01:
		nasOff(in, r)
		return
	case code == faults.CodeNAS03:
		if in.NASUser == "" {
			r.NeedsNASUser = true
			r.NASFault = faults.CodeNAS03
			r.fail(faults.CodeNAS03 + ": the NAS does not accept the account of AAM Backup. " + probeNeedsNU)
			return
		}
		if !adoptNASUser(ctx, d, in, r) {
			return
		}
	default:
		r.NASFault = orCode(code, faults.CodeNAS07)
		r.warn(r.NASFault + ": AAM Backup could not connect to the NAS. AAM Backup did not do the NAS checks. Setup kept the settings.")
		return
	}

	// Step 3: ARP MAC and the directed broadcast of the NAS subnet.
	probeWoL(ctx, d, in, host, r)

	// Step 4: the abort probe, only when the answers ask for a shutdown after backup.
	probeShutdownAnswer(ctx, d, in, host, r)

	// Step 5: the write canary on the NAS folder.
	probeCanary(ctx, d, in, r)
}

// nasOff records the degraded run: every NAS probe is skipped and nothing is connected (SET-079, SET-114).
func nasOff(in ProbeInput, r *ProbeReport) {
	r.NASOff = true
	r.Canary = CanaryResult{Skipped: true}
	r.warn("The NAS is off (port 445 is closed). AAM Backup did not do the NAS checks. " + probeWoLOff)
	if in.ShutdownAfterBackup {
		r.warn("AAM Backup did not test the shutdown because the NAS is off. Setup kept nas.shutdown_after_backup as you answered.")
	}
}

// adoptNASUser connects with the NAS user and password from the answers and, on success, stores
// the password (SaveSecret) and sets nas.username. It returns false when the NAS leg must stop.
func adoptNASUser(ctx context.Context, d ProbeDeps, in ProbeInput, r *ProbeReport) bool {
	if err := nasConnect(ctx, d, in.NASPath, in.NASUser, probeSecret(in.NASPassword)); err != nil {
		code := orCode(faultCode(err), faults.CodeNAS07)
		r.NASFault = code
		if code == faults.CodeNAS03 {
			r.fail(code + ": The NAS does not accept the NAS user or the password. Check them in the install wizard. Then run the install again.")
		} else {
			r.warn(code + ": AAM Backup could not connect to the NAS with the NAS user. Setup kept the settings.")
		}
		return false
	}
	if d.SaveSecret == nil {
		r.fail("AAM Backup could not save the NAS password: there is no secrets store.")
		return false
	}
	if err := d.SaveSecret(probeSecretNAS, in.NASPassword); err != nil {
		r.fail("AAM Backup could not save the NAS password. AAM Backup cannot copy files to the NAS.")
		return false
	}
	r.NASUsername = in.NASUser
	r.NASPasswordStored = true
	r.info("The NAS accepts the NAS user. AAM Backup saved nas.username and the NAS password.")
	return true
}

// probeWoL resolves the NAS MAC by ARP (unless nas.wol.mac is already set) and the broadcast of
// the local NIC that shares the NAS subnet (SET-073..075). A failure turns Wake-on-LAN off with a
// report line; install is not failed.
func probeWoL(ctx context.Context, d ProbeDeps, in ProbeInput, host string, r *ProbeReport) {
	ip, err := nasIPv4(ctx, d, host)
	if err != nil {
		r.warn("The NAS host has no IPv4 address. " + probeWoLOff)
		return
	}
	bcast, err := localBroadcast(d, ip)
	if err != nil {
		r.warn("The main server has no address in the NAS network. " + probeWoLOff)
		return
	}
	mac := in.WoLMAC
	if mac == "" {
		found, err := d.ARP.SendARP(ip)
		if err != nil {
			r.warn("The NAS did not answer. " + probeWoLOff)
			return
		}
		mac = found
	}
	r.WoLMAC = mac
	r.WoLBroadcast = bcast
	r.WoLEnabled = true
	if in.WoLMAC != "" {
		r.info(fmt.Sprintf("Wake-on-LAN: MAC %s, broadcast %s", mac, bcast))
	} else {
		r.info(fmt.Sprintf("Setup found this NAS MAC address: %s (broadcast address %s). This is only information. Setup did not turn on wake-up. To use wake-up, type it in Settings.", mac, bcast))
	}
}

// probeShutdownAnswer runs the abort probe and sets nas.shutdown_after_backup (SET-076..078).
// Only a refused probe turns the answer off; an accepted one keeps it as answered.
func probeShutdownAnswer(ctx context.Context, d ProbeDeps, in ProbeInput, host string, r *ProbeReport) {
	if !in.ShutdownAfterBackup {
		r.ShutdownAfterBackup = false
		return
	}
	refused, warn, err := ProbeShutdownRefused(ctx, d, host)
	switch {
	case errors.Is(err, ErrShutdownLocalHost):
		r.ShutdownAfterBackup = false
		r.warn("The NAS host is the main server. Setup turned off shutdown after backup, so the main server does not shut down.")
	case err != nil:
		r.ShutdownAfterBackup = false
		r.warn("Setup turned off shutdown after backup. AAM Backup could not check the NAS host: " + err.Error())
	case refused:
		r.ShutdownAfterBackup = false
		r.warn(probeStayOn + " (Setup turned off shutdown after backup)")
	default:
		r.ShutdownAfterBackup = true
		r.info("NAS shutdown test: the NAS accepts a remote shutdown")
	}
	if warn != "" {
		r.warn(warn)
	}
}

// probeCanary runs the write canary (SET-110..114). A refused create with the service identity
// is handled like step 1: the NAS user is offered, the explicit connection is made and the canary
// is run once more. A refusal that remains is exit 1; a path or delete problem is only a WARN.
func probeCanary(ctx context.Context, d ProbeDeps, in ProbeInput, r *ProbeReport) {
	cres := RunNASCanary(d, in.NASPath)
	if cres.Fault == faults.CodeNAS03 && r.NASUsername == "" {
		if in.NASUser == "" {
			r.Canary = cres
			r.NeedsNASUser = true
			r.NASFault = faults.CodeNAS03
			r.fail(faults.CodeNAS03 + ": the NAS does not accept the test file from the account of AAM Backup. " + probeNeedsNU)
			return
		}
		if !adoptNASUser(ctx, d, in, r) {
			r.Canary = cres
			return
		}
		cres = RunNASCanary(d, in.NASPath)
	}
	r.Canary = cres
	switch {
	case cres.Fault == faults.CodeNAS03:
		r.NASFault = cres.Fault
		r.fail(cres.Warn)
	case cres.Fault != "":
		r.NASFault = cres.Fault
		r.warn(cres.Warn)
	case cres.Warn != "":
		r.warn(cres.Warn)
	}
}

// BroadcastFor returns the IPv4 directed broadcast of a host CIDR such as "192.168.1.20/24".
func BroadcastFor(cidr string) (string, error) {
	ip, ipn, err := net.ParseCIDR(cidr)
	if err != nil {
		return "", fmt.Errorf("setup: %q is not a CIDR: %w", cidr, err)
	}
	v4 := ip.To4()
	if v4 == nil {
		return "", fmt.Errorf("setup: broadcast of %q: only IPv4 is supported", cidr)
	}
	mask := ipn.Mask
	if len(mask) == net.IPv6len {
		mask = mask[12:]
	}
	if len(mask) != net.IPv4len {
		return "", fmt.Errorf("setup: broadcast of %q: unexpected mask length %d", cidr, len(mask))
	}
	bcast := make(net.IP, net.IPv4len)
	for i := range bcast {
		bcast[i] = v4[i] | ^mask[i]
	}
	return bcast.String(), nil
}

// ProbeShutdownRefused runs the harmless `shutdown /m \\host /a` probe. It returns refused=true
// for exit 5, 53, 1722, a timeout and spawn errors, refused=false for exit 1116, and a warn text for an
// unexpected exit 0 (accepted) or any other exit (refused). It returns ErrShutdownLocalHost without running
// the tool when host is this machine, and an error without running it when host cannot be checked.
func ProbeShutdownRefused(ctx context.Context, d ProbeDeps, host string) (bool, string, error) {
	d = d.withDefaults()
	local, err := nasHostIsLocal(ctx, d, host)
	if err != nil {
		return false, "", fmt.Errorf("setup: shutdown probe not run, the NAS host %q could not be checked: %w", host, err)
	}
	if local {
		return false, "", ErrShutdownLocalHost
	}

	res := d.RunTool(ctx, "shutdown", []string{"/m", `\\` + host, "/a"}, probeShutdownLimit)
	switch {
	case res.SpawnErr != nil:
		return true, "", nil
	case res.TimedOut:
		return true, "shutdown /m /a timed out; treated as refused", nil
	}
	switch res.Exit {
	case shutdownAbortAccepted:
		return false, "", nil
	case shutdownAccessDenied, shutdownPathNotFound, shutdownRPCUnavail:
		return true, "", nil
	case 0:
		return false, "shutdown /m /a exited 0, which is unexpected; treated as accepted", nil
	default:
		return true, fmt.Sprintf("shutdown /m /a exited %d, which is not a known answer; treated as refused", res.Exit), nil
	}
}

// nasHostIsLocal reports whether host is this machine, with the same guard as the nas target
// (loopback, this PC's addresses, this computer name; spec 12 s6.11). A lookup error is returned
// so the caller fails closed.
func nasHostIsLocal(ctx context.Context, d ProbeDeps, host string) (bool, error) {
	if host == "" || strings.ContainsAny(host, `\/ `) {
		return false, fmt.Errorf("%q is not a host name", host)
	}
	s, err := d.nasTarget(`\\`+host+`\probe`, "", nil)
	if err != nil {
		return false, err
	}
	return s.DestIsLocal(ctx, "")
}

// withDefaults fills every nil seam with the production implementation (Windows Server 2016..11 APIs).
func (d ProbeDeps) withDefaults() ProbeDeps {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Dial == nil {
		d.Dial = winsys.RealPorts{Timeout: probeDialTimeout}.Dial
	}
	if d.WNet == nil {
		d.WNet = winsys.RealWNet{}
	}
	if d.ARP == nil {
		d.ARP = winsys.RealARP{}
	}
	if d.RunTool == nil {
		d.RunTool = winsys.RunSystemTool
	}
	if d.LookupIP == nil {
		d.LookupIP = probeLookupIP
	}
	if d.LocalCIDRs == nil {
		d.LocalCIDRs = probeLocalCIDRs
	}
	if d.ComputerName == "" {
		if name, err := os.Hostname(); err == nil {
			d.ComputerName = name
		}
	}
	if d.FS == nil {
		d.FS = OSCanaryFS{}
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return d
}

// nasTarget builds the nas target for path with the probe seams. An empty user is the service
// identity; secrets is read only for an explicit user.
func (d ProbeDeps) nasTarget(path, user string, secrets nas.SecretGetter) (*nas.SMB, error) {
	return nas.New(nas.Options{
		Path:     path,
		Username: user,
		Deps: nas.Deps{
			Now:        d.Now,
			Dial:       d.Dial,
			WNet:       d.WNet,
			RunTool:    d.RunTool,
			LookupIP:   d.LookupIP,
			LocalAddrs: d.localAddrs(),
			Secrets:    secrets,
			Log:        d.Log,
		},
	})
}

// localAddrs adapts LocalCIDRs and ComputerName to the nas local-host guard.
func (d ProbeDeps) localAddrs() func() ([]net.IP, string, error) {
	return func() ([]net.IP, string, error) {
		cidrs, err := d.LocalCIDRs()
		if err != nil {
			return nil, "", err
		}
		ips := make([]net.IP, 0, len(cidrs))
		for _, c := range cidrs {
			ip, _, err := net.ParseCIDR(c)
			if err != nil {
				return nil, "", fmt.Errorf("setup: local address %q: %w", c, err)
			}
			ips = append(ips, ip)
		}
		return ips, d.ComputerName, nil
	}
}

// nasConnect is the connect half of nas.Prepare without a wake: the probe only checks port 445
// and never sends a magic packet. An empty user is the service identity.
func nasConnect(ctx context.Context, d ProbeDeps, path, user string, secrets nas.SecretGetter) error {
	s, err := d.nasTarget(path, user, secrets)
	if err != nil {
		return err
	}
	return s.Prepare(ctx, d.Log, target.PrepareOptions{NoWake: true})
}

// probeSecret serves the NAS password typed in the answers to nas.connect, so the password is
// never written to the store before the connection succeeded.
type probeSecret string

// Get returns the password for nas_password and an error for any other name.
func (p probeSecret) Get(name string) (string, error) {
	if name != probeSecretNAS {
		return "", fmt.Errorf("setup probes: no secret %q", name)
	}
	return string(p), nil
}

// ProbeNASConnect is the read-only connect of the probes for other callers (`aam doctor`): it checks port 445
// and the connection with the given identity, never wakes the NAS and never sends a packet. An empty user is the
// service identity; secrets is read only for an explicit user. Zero-value seams in d use the production ones.
// The error carries the AAM code of a target fault (AAM-NAS-01 off, AAM-NAS-03 refused).
func ProbeNASConnect(ctx context.Context, d ProbeDeps, path, user string, secrets nas.SecretGetter) error {
	return nasConnect(ctx, d.withDefaults(), path, user, secrets)
}

// ProbeFaultCode returns the AAM code of a nas or target fault, or "" for any other error.
func ProbeFaultCode(err error) string { return faultCode(err) }

// faultCode returns the AAM code of a nas or target fault, or "" for any other error.
func faultCode(err error) string {
	var fe *target.FaultError
	if errors.As(err, &fe) {
		return fe.Code
	}
	return ""
}

func orCode(code, def string) string {
	if code == "" {
		return def
	}
	return code
}

// nasIPv4 resolves the NAS host to its first IPv4 address.
func nasIPv4(ctx context.Context, d ProbeDeps, host string) (net.IP, error) {
	ips, err := d.LookupIP(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
	}
	return nil, fmt.Errorf("setup: %s has no IPv4 address", host)
}

// localBroadcast returns the directed broadcast of the local NIC whose subnet contains nasIP.
func localBroadcast(d ProbeDeps, nasIP net.IP) (string, error) {
	cidrs, err := d.LocalCIDRs()
	if err != nil {
		return "", err
	}
	for _, c := range cidrs {
		_, ipn, err := net.ParseCIDR(c)
		if err != nil {
			continue
		}
		if ipn.Contains(nasIP) {
			return BroadcastFor(c)
		}
	}
	return "", errors.New("setup: no local address shares the NAS subnet")
}

// probeLookupIP resolves host with the system resolver, honouring ctx.
func probeLookupIP(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

// probeLocalCIDRs returns this machine's non-loopback IPv4 addresses as host CIDRs (net.InterfaceAddrs).
func probeLocalCIDRs() ([]string, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.IsLoopback() || ipn.IP.To4() == nil {
			continue
		}
		out = append(out, ipn.String())
	}
	return out, nil
}

// warn records a WARN line: it is kept in Warnings and printed in the report.
func (r *ProbeReport) warn(msg string) {
	r.Warnings = append(r.Warnings, msg)
	r.Report += "WARN " + msg + "\n"
}

// fail records a FAIL line and sets the exit code to 1 (a required probe failed).
func (r *ProbeReport) fail(msg string) {
	r.Exit = 1
	r.Report += "FAIL " + msg + "\n"
}

// info records a plain report line.
func (r *ProbeReport) info(msg string) {
	r.Report += msg + "\n"
}
