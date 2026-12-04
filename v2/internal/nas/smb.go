package nas

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"aam/internal/core/target"
	"aam/internal/winsys"
)

// Settings is the store surface used for nas_woken_by_us (satisfied by a store wrapper).
type Settings interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string) error
}

// SecretGetter reads named secrets (satisfied by secrets.Store).
type SecretGetter interface {
	Get(name string) (string, error)
}

// Deps holds every side effect of the nas target; tests inject fakes (spec 12 s3).
type Deps struct {
	Now        func() time.Time
	Sleep      func(ctx context.Context, d time.Duration) error
	Dial       func(ctx context.Context, network, addr string) (net.Conn, error)
	SendUDP    func(addr string, payload []byte) error
	WNet       winsys.WNet
	DiskFree   func(path string) (int64, error)
	RunTool    func(ctx context.Context, name string, args []string, limit time.Duration) winsys.ToolResult
	Settings   Settings
	Secrets    SecretGetter
	LocalAddrs func() ([]net.IP, string, error)
	LookupIP   func(ctx context.Context, host string) ([]net.IP, error)
	Log        *slog.Logger

	// ClockResult returns the clock check result of the run ("OK", "SKEWED" or "UNVERIFIED") for the
	// versions purge (spec 12 s6.8 step 1). Nil means UNVERIFIED. The app wires the real check (C18).
	ClockResult func() string
}

// Options configures an SMB target. Values are validated by config (spec 01 s6); New
// re-checks only the UNC shape of Path.
type Options struct {
	Path                  string // nas.path (validated UNC, 03 s8.1)
	Username              string // nas.username ("" = service identity)
	WoLEnabled            bool   // nas.wol.enabled
	WoLMAC                string // nas.wol.mac
	WoLBroadcast          string // nas.wol.broadcast (IPv4)
	ShutdownAfterBackup   bool   // nas.shutdown_after_backup
	VersionsRetentionDays int    // nas.versions_retention_days
	SourceMode            string // source.mode: "fy" | "whole_drive"
	Deps                  Deps
}

// SMB is the nas target. Its fields are set by New only.
type SMB struct {
	opts      Options
	host      string
	share     string
	root      string
	shareRoot string
	deps      Deps

	secretMu sync.Mutex // guards password
	password string     // NAS password read by the last explicit connect; "" otherwise (RedactValues)
}

// uncPath is the parsed form of a configured UNC path (spec 12 s6.1).
type uncPath struct {
	Host      string
	Share     string
	Root      string // configured path without a trailing backslash
	ShareRoot string // \\host\share
}

// parseUNC parses \\host\share[\folder...] (spec 12 s6.1). Any other shape is an error.
// One trailing backslash is stripped; empty host, share or folder elements are errors.
func parseUNC(p string) (uncPath, error) {
	if !strings.HasPrefix(p, `\\`) {
		return uncPath{}, fmt.Errorf("nas path %q is not a UNC path", p)
	}
	root := strings.TrimSuffix(p, `\`)
	parts := strings.Split(strings.TrimPrefix(root, `\\`), `\`)
	if len(parts) < 2 {
		return uncPath{}, fmt.Errorf("nas path %q has no share", p)
	}
	for _, part := range parts {
		if part == "" {
			return uncPath{}, fmt.Errorf("nas path %q has an empty host, share or folder element", p)
		}
	}
	host, share := parts[0], parts[1]
	return uncPath{
		Host:      host,
		Share:     share,
		Root:      root,
		ShareRoot: `\\` + host + `\` + share,
	}, nil
}

// New builds the SMB target. It fails only when Options.Path is not \\host\share[...]
// (a programming error: config validated it already). Nil Deps funcs get the real
// production implementations.
func New(o Options) (*SMB, error) {
	u, err := parseUNC(o.Path)
	if err != nil {
		return nil, err
	}
	d := o.Deps
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.LocalAddrs == nil {
		d.LocalAddrs = systemLocalAddrs
	}
	if d.LookupIP == nil {
		d.LookupIP = systemLookupIP
	}
	if d.Sleep == nil {
		d.Sleep = sleepCtx
	}
	if d.Dial == nil {
		d.Dial = winsys.RealPorts{Timeout: port445DialTimeout}.Dial
	}
	if d.SendUDP == nil {
		d.SendUDP = sendBroadcastUDP
	}
	if d.WNet == nil {
		d.WNet = winsys.RealWNet{}
	}
	if d.DiskFree == nil {
		d.DiskFree = winsys.RealDiskFree{}.DiskFreeBytes
	}
	if d.RunTool == nil {
		d.RunTool = winsys.RunSystemTool
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &SMB{
		opts:      o,
		host:      u.Host,
		share:     u.Share,
		root:      u.Root,
		shareRoot: u.ShareRoot,
		deps:      d,
	}, nil
}

// LoginUser is the user name the NAS login gives to WNet (F-7, scale test F1). A bare name ("aambackup") is
// qualified with the host of nas.path ("NASHOST\aambackup"): the NAS user is a local account on the NAS
// (CLIENT_PREREQUISITES), and WNetAddConnection2 with a bare name resolves it against this machine's logon
// session and failed with 1312, while HOST\user connected. A name with a host or domain part, an empty name
// (service identity) and an unparsable path are returned unchanged. An IP host is not a login domain, so with
// an IP in nas.path a bare name is also returned unchanged (lab lanes use IP paths with bare users, a proven
// form); give NASNAME\user there. config.toml is never rewritten.
func LoginUser(path, user string) string {
	if user == "" || strings.ContainsAny(user, `\@`) {
		return user
	}
	u, err := parseUNC(path)
	if err != nil {
		return user
	}
	if net.ParseIP(u.Host) != nil {
		return user
	}
	return u.Host + `\` + user
}

// LoginUser is the effective NAS login name of this target (LoginUser of nas.path and nas.username).
func (s *SMB) LoginUser() string { return LoginUser(s.opts.Path, s.opts.Username) }

// systemLocalAddrs returns the IP addresses of this machine's interfaces and its hostname.
func systemLocalAddrs() ([]net.IP, string, error) {
	name, err := os.Hostname()
	if err != nil {
		return nil, "", err
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, name, err
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok {
			ips = append(ips, ipn.IP)
		}
	}
	return ips, name, nil
}

// systemLookupIP resolves host with the system resolver, honouring ctx.
func systemLookupIP(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

// Name returns "nas".
func (s *SMB) Name() string { return "nas" }

// Kind returns "smb".
func (s *SMB) Kind() string { return "smb" }

// Root returns nas.path without a trailing backslash.
func (s *SMB) Root() string { return s.root }

// Remote returns Root() + `\` + p.FY, or Root() when p.FY is empty (spec 03 s13.1). A bare share
// root (\\host\share) gets a trailing backslash: rclone v1.76.0 on Windows hangs on the bare UNC
// share root (lsjson prints "[" and never returns) while \\host\share\ lists normally. Folder
// roots are left as they are.
func (s *SMB) Remote(p target.Pass) string {
	if p.FY == "" {
		if s.root == s.shareRoot {
			return s.root + `\`
		}
		return s.root
	}
	return s.root + `\` + p.Dir()
}

// Env returns nil: the SMB session comes from WNetAddConnection2W in the service logon
// session (spec 03 s13.3).
func (s *SMB) Env() []string { return nil }

// Host returns the host part of the UNC path.
func (s *SMB) Host() string { return s.host }

// ShareRoot returns \\host\share.
func (s *SMB) ShareRoot() string { return s.shareRoot }

// VersionsDir returns the rclone --backup-dir of one pass on this share (spec 07 s6.8.2, spec 12
// s6.7). It is the target.Versioned hook the runner type-asserts; the mode is source.mode.
func (s *SMB) VersionsDir(fy string, syncStartedAt time.Time) string {
	return VersionsDir(s.root, s.opts.SourceMode, fy, syncStartedAt)
}

// SMB is the nas target: the runner gets its --backup-dir through target.Versioned.
var _ target.Versioned = (*SMB)(nil)

// DestIsLocal reports whether the host of root (Root() when root is "") resolves to this
// machine: loopback, unspecified, this machine's addresses, or this machine's hostname
// (spec 12 s6.11; guard AAM-DST-07). A failed lookup returns the error (callers fail closed).
func (s *SMB) DestIsLocal(ctx context.Context, root string) (bool, error) {
	if root == "" {
		root = s.root
	}
	u, err := parseUNC(root)
	if err != nil {
		return false, err
	}
	host := u.Host

	localIPs, hostname, err := s.deps.LocalAddrs()
	if err != nil {
		return false, err
	}
	if strings.EqualFold(host, "localhost") {
		return true, nil
	}
	if first, _, _ := strings.Cut(host, "."); hostname != "" && strings.EqualFold(first, hostname) {
		return true, nil
	}

	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		ips, err = s.deps.LookupIP(ctx, host)
		if err != nil {
			return false, err
		}
	}
	if len(ips) == 0 {
		return false, errors.New("nas host " + host + " resolved to no addresses")
	}
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsUnspecified() {
			return true, nil
		}
		for _, local := range localIPs {
			if ip.Equal(local) {
				return true, nil
			}
		}
	}
	return false, nil
}
