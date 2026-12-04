package cli

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aam/internal/app"
	"aam/internal/applog"
	"aam/internal/clockcheck"
	"aam/internal/cloud"
	"aam/internal/config"
	"aam/internal/core/target"
	"aam/internal/doctor"
	"aam/internal/lab"
	"aam/internal/mail"
	"aam/internal/notify"
	"aam/internal/paths"
	"aam/internal/rclone"
	"aam/internal/secrets"
	"aam/internal/store"
	"aam/internal/web"
	"aam/internal/winsys"
)

// Production seams of `aam doctor` (19 s3, 22 s6.1). liveDoctorOps builds doctor.Deps from the installed paths,
// the config and the secrets, runs doctor.Run and maps each Check to a DoctorCheck. Doctor only reads; the one write
// is the zero-byte probe object of row 23 under the cloud prefix.

// errRcloneRun is returned when an rclone step could not run to completion (spawn failure or killed).
var errRcloneRun = errors.New("rclone did not run to completion")

// errCloudList is returned when the prefix listing or the marker read fails for a reason other than auth or bucket.
var errCloudList = errors.New("cloud listing failed")

// liveDoctorOps is the production DoctorOps.
type liveDoctorOps struct {
	paths paths.Paths
	now   func() time.Time
	log   *slog.Logger
}

// newLiveDoctorOps builds the live DoctorOps used by Main.
func newLiveDoctorOps(p paths.Paths, now func() time.Time) liveDoctorOps {
	return liveDoctorOps{paths: p, now: now}
}

// Run loads what doctor needs, runs every check of the mode and returns the results in the s6.2 order.
func (o liveDoctorOps) Run(ctx context.Context, quick bool) []DoctorCheck {
	checks := o.checks(ctx, quick)
	out := make([]DoctorCheck, 0, len(checks))
	for _, c := range checks {
		out = append(out, DoctorCheck{Name: c.ID, Result: string(c.State), Detail: c.Message})
	}
	return out
}

// checks is the doctor.Run call behind Run, with the doctor.Check values unmapped. The support bundle uses it too
// (24 s3 Env.Doctor). A config that does not load leaves the cloud and mail probes unset, so their rows are SKIPPED
// and the config check reports why.
func (o liveDoctorOps) checks(ctx context.Context, quick bool) []doctor.Check {
	cfg, _, err := config.LoadAndValidate(o.paths.Config(), config.DefaultEnv())
	if err != nil {
		cfg = nil
	}
	sec := secrets.Open(o.paths.Secrets(), winsys.DPAPI{})

	log := o.log
	if log == nil {
		log = applog.Discard()
	}

	d := doctor.Deps{
		Paths: o.paths,
		Now:   o.now,
		Win:   liveWinOps{},
		LoadConfig: func(path string) (*config.Config, []config.Problem, error) {
			return config.LoadAndValidate(path, config.DefaultEnv())
		},
		LoadSecrets: func(string) (*secrets.Store, error) { return sec, nil },
		OpenDB: func(ctx context.Context) (*store.DB, error) {
			db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: o.paths.Root, Now: o.now})
			return db, err
		},
		Clock:         o.clock,
		Host:          liveHostProbe{},
		HTTP:          notify.ProbeHealthcheck,
		RcloneVersion: o.rcloneVersion,
		SuppliedCert:  o.suppliedCert,
		Log:           log,
	}
	if cfg != nil {
		d.HTTP = notify.HealthcheckProbe(cfg.Network.Proxy)
		d.Cloud = newLiveCloudProbe(cfg, sec, o.paths)
		if cfg.NAS != nil {
			d.NAS = newLiveNASProbe(cfg, sec, log)
		}
		d.Mail = liveMailProbe{settings: mailSettingsOf(cfg), sec: sec}
	}

	return doctor.Run(ctx, d, quick)
}

// suppliedCert checks the certificate the owner supplied in the tls folder with the dashboard's own rule
// (web.LoadSuppliedCert), against this computer's names and addresses.
func (o liveDoctorOps) suppliedCert(now time.Time) (bool, string) {
	var names web.CertNames
	names.Computer, names.FQDN, _ = winsys.ComputerNames()
	names.IPv4, _ = winsys.LocalIPv4s()
	_, present, reason := web.LoadSuppliedCert(o.paths, now, names)
	return present, reason
}

// rcloneVersion runs `rclone version` through the rclone wrapper. A version that differs from the pinned one is
// returned with no error, so that row 1 reports the difference as a WARN.
func (o liveDoctorOps) rcloneVersion(ctx context.Context) (string, error) {
	tool := rclone.NewTool(o.paths.RcloneExe(), o.now, app.StopGrace, nil)
	ver, fault := tool.CheckVersion(ctx, o.paths.RunDir())
	if ver == "" {
		return "", fmt.Errorf("rclone gave no version (%s)", fault)
	}
	return ver, nil
}

// clock is the online clock row (19 s6.2 row 19, full mode). The newest run start comes from the database, which the
// offline fallback of clockcheck needs. A database that cannot be read leaves that start unknown.
func (o liveDoctorOps) clock(ctx context.Context) clockcheck.Result {
	var last time.Time
	db, _, err := store.Open(ctx, store.OpenOptions{Mode: store.ModeTool, Root: o.paths.Root, Now: o.now})
	if err == nil {
		defer db.Close()
		if runs, err := db.ListRuns(ctx, store.RunFilter{Limit: 1000}); err == nil {
			for _, r := range runs {
				if r.StartedAt != nil && r.StartedAt.After(last) {
					last = *r.StartedAt
				}
			}
		}
	}
	proxy := ""
	if cfg, _, err := config.LoadAndValidate(o.paths.Config(), config.DefaultEnv()); err == nil && cfg != nil {
		proxy = cfg.Network.Proxy
	}
	return app.ClockChecker(o.now, proxy).Check(ctx, o.now(), last, clockcheck.ForFY)
}

// mailSettingsOf maps the notification settings to the SMTP settings of mail.Probe.
func mailSettingsOf(cfg *config.Config) mail.Settings {
	n := cfg.Notifications
	return mail.Settings{Host: n.SMTPHost, Port: n.SMTPPort, Username: n.SMTPUsername, Sender: n.Sender}
}

// liveMailProbe is the production doctor.MailProbe (row 32): mail.Probe with the stored SMTP password.
type liveMailProbe struct {
	settings mail.Settings
	sec      *secrets.Store
}

// Probe connects, runs STARTTLS and AUTH and quits. A missing password is passed on as an empty one, which
// mail.Probe reports at stage "validate".
func (m liveMailProbe) Probe(ctx context.Context) mail.ProbeResult {
	pw, err := m.sec.Get(secrets.NameSMTPPassword)
	if err != nil {
		pw = ""
	}
	return mail.Probe(ctx, m.settings, pw, mail.Options{})
}

// liveCloudProbe is the production doctor.CloudProbe. It wraps cloud.GCS (the key and the rclone environment) and
// the rclone wrapper (lsjson, marker read, probe object copy and delete). It never calls the bucket settings API.
type liveCloudProbe struct {
	gcs    cloudProbeTarget
	tool   *rclone.Tool
	runDir string
}

// newLiveCloudProbe builds the probe for the configured bucket and prefix.
func newLiveCloudProbe(cfg *config.Config, sec *secrets.Store, p paths.Paths) *liveCloudProbe {
	var gcs cloudProbeTarget = cloud.New(cloud.Options{Bucket: cfg.Cloud.Bucket, Prefix: cfg.Cloud.Prefix, Secrets: sec})
	// In a lab with cloud_root, the probe checks the bucket stand-in, as the service uses it.
	if t, err := app.CloudTarget(cloud.Options{Bucket: cfg.Cloud.Bucket, Prefix: cfg.Cloud.Prefix, Secrets: sec}); err == nil {
		if ct, ok := t.(cloudProbeTarget); ok {
			gcs = ct
		}
	}
	return &liveCloudProbe{
		gcs:    gcs,
		tool:   rclone.NewTool(p.RcloneExe(), lab.NowFunc(), app.StopGrace, nil).WithProxy(cfg.Network.Proxy),
		runDir: p.RunDir(),
	}
}

// cloudProbeTarget is what the probe needs of the cloud target (cloud.GCS, or the lab's cloud.Local).
type cloudProbeTarget interface {
	Prepare(ctx context.Context, log *slog.Logger, o target.PrepareOptions) error
	Env() []string
	RedactValues() []string
	Root() string
}

// prepare loads the key into the rclone environment. Any failure here means the key cannot be used.
func (c *liveCloudProbe) prepare(ctx context.Context) ([]string, error) {
	if err := c.gcs.Prepare(ctx, nil, target.PrepareOptions{}); err != nil {
		return nil, doctor.ErrCloudAuth
	}
	return c.gcs.Env(), nil
}

// run executes one rclone step with the key environment. A step that exits non-zero is returned as a result, not
// as an error, so that callers can read its exit code and messages.
func (c *liveCloudProbe) run(ctx context.Context, env []string, step string, args []string) (rclone.Result, error) {
	res, err := c.tool.Run(ctx, rclone.Request{
		Step:   step,
		Args:   args,
		Env:    env,
		RunDir: c.runDir,
		Limit:  rclone.StepLimitMarker,
		Redact: c.gcs.RedactValues(),
	})
	if err != nil {
		return res, err
	}
	if res.SpawnErr != nil || res.Killed != "" {
		return res, errRcloneRun
	}
	return res, nil
}

// Reach dials storage.googleapis.com:443 and completes the TLS handshake (row 20).
func (c *liveCloudProbe) Reach(ctx context.Context) error {
	d := &tls.Dialer{NetDialer: &net.Dialer{}, Config: &tls.Config{MinVersion: tls.VersionTLS12}}
	conn, err := d.DialContext(ctx, "tcp", "storage.googleapis.com:443")
	if err != nil {
		return err
	}
	return conn.Close()
}

// List is `rclone lsjson --max-depth 1` of the prefix and, when the prefix holds objects, the marker read (row 21).
// Exit 3 on the listing is a brand-new prefix (empty). Auth and bucket faults are mapped to the sentinels.
func (c *liveCloudProbe) List(ctx context.Context) (doctor.ListResult, error) {
	env, err := c.prepare(ctx)
	if err != nil {
		return doctor.ListResult{}, err
	}
	args, err := rclone.BuildProbe(rclone.KindGCS, c.gcs.Root(), c.runDir)
	if err != nil {
		return doctor.ListResult{}, errCloudList
	}
	res, err := c.run(ctx, env, "probe", args)
	if err != nil {
		return doctor.ListResult{}, err
	}
	if res.Exit != 0 {
		if cerr := rcloneFault(res); cerr != nil {
			return doctor.ListResult{}, cerr
		}
		if res.Exit == 3 {
			return doctor.ListResult{Empty: true}, nil
		}
		return doctor.ListResult{}, errCloudList
	}
	stdout, err := rclone.ReadStdout(res, rclone.OutputCap)
	if err != nil {
		return doctor.ListResult{}, errCloudList
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(stdout, &entries); err != nil {
		return doctor.ListResult{}, errCloudList
	}
	if len(entries) == 0 {
		return doctor.ListResult{Empty: true}, nil
	}

	margs, err := rclone.BuildMarkerRead(rclone.KindGCS, c.gcs.Root(), c.runDir)
	if err != nil {
		return doctor.ListResult{}, errCloudList
	}
	mres, err := c.run(ctx, env, "marker_read", margs)
	if err != nil {
		return doctor.ListResult{}, err
	}
	switch mres.Exit {
	case 0:
	case 3:
		return doctor.ListResult{}, nil
	default:
		return doctor.ListResult{}, errCloudList
	}
	out := doctor.ListResult{MarkerPresent: true}
	if body, err := rclone.ReadStdout(mres, rclone.OutputCap); err == nil {
		var info target.MarkerInfo
		if json.Unmarshal(body, &info) == nil {
			out.MarkerID = info.MarkerID
		}
	}
	return out, nil
}

// BucketSettings is row 22. The objectAdmin key cannot call storage.buckets.get (SPK-14), so the production probe
// always reports ErrSettingsDenied and the row is SKIPPED.
func (c *liveCloudProbe) BucketSettings(context.Context) (doctor.BucketSettings, error) {
	return doctor.BucketSettings{}, doctor.ErrSettingsDenied
}

// RoleProbe is row 23: copy a zero-byte object _aam_doctor_probe_<rand> under the prefix, then delete it. A failed
// copy is ErrWriteDenied (or the auth sentinel); a failed delete is reported through Deleted=false.
func (c *liveCloudProbe) RoleProbe(ctx context.Context) (doctor.RoleResult, error) {
	var res doctor.RoleResult
	env, err := c.prepare(ctx)
	if err != nil {
		return res, err
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return res, errCloudList
	}
	res.Object = "_aam_doctor_probe_" + hex.EncodeToString(suffix[:])

	src := filepath.Join(c.runDir, "doctor_probe.empty")
	if err := os.WriteFile(src, nil, 0o600); err != nil {
		return res, errCloudList
	}
	defer os.Remove(src)

	dst := c.gcs.Root() + "/" + res.Object
	wargs, err := rclone.BuildProbeObjectWrite(rclone.KindGCS, src, dst, c.runDir)
	if err != nil {
		return res, errCloudList
	}
	wres, err := c.run(ctx, env, "probe_object", wargs)
	if err != nil {
		return res, err
	}
	if wres.Exit != 0 {
		if cerr := rcloneFault(wres); errors.Is(cerr, doctor.ErrCloudAuth) {
			return res, cerr
		}
		return res, doctor.ErrWriteDenied
	}

	dargs, err := rclone.BuildProbeObjectDelete(rclone.KindGCS, dst, c.runDir)
	if err != nil {
		return res, nil
	}
	dres, err := c.run(ctx, env, "probe_object_delete", dargs)
	res.Deleted = err == nil && dres.Exit == 0
	return res, nil
}

// rcloneFault maps the messages of a failed rclone step to the cloud sentinels, or nil when none applies.
func rcloneFault(res rclone.Result) error {
	lines := append([]string(nil), res.StderrLines...)
	for _, l := range res.Summary.FinalAttemptErrors {
		lines = append(lines, l.Msg)
	}
	for _, line := range lines {
		l := strings.ToLower(line)
		switch {
		case strings.Contains(l, "invalid_grant"), strings.Contains(l, "unauthorized"),
			strings.Contains(l, "forbidden"), strings.Contains(l, " 401"), strings.Contains(l, " 403"):
			return doctor.ErrCloudAuth
		case strings.Contains(l, "bucket not found"), strings.Contains(l, "bucket does not exist"),
			strings.Contains(l, " 404"):
			return doctor.ErrBucketNotFound
		}
	}
	return nil
}

// liveWinOps is the production doctor.WinOps. Every read is delegated to winsys.
type liveWinOps struct{}

var _ doctor.WinOps = liveWinOps{}

func (liveWinOps) IsElevated() bool { return winsys.IsElevated() }

func (liveWinOps) QueryService(name string) (winsys.ServiceInfo, error) {
	return winsys.QueryService(name)
}

func (liveWinOps) QueryServiceConfig(name string) (winsys.ServiceConfig, error) {
	return winsys.QueryServiceConfig(name)
}

func (liveWinOps) AccountRights(account string) ([]string, error) {
	return winsys.AccountRights(account)
}

func (liveWinOps) QueryTask(name string) (winsys.TaskInfo, error) {
	return winsys.QueryTask(name)
}

func (liveWinOps) QueryFirewall(name string) (winsys.FirewallRuleInfo, error) {
	return winsys.QueryFirewall(name)
}

func (liveWinOps) EventSourceRegistered(name string) (bool, error) {
	return winsys.EventSourceRegistered(name)
}

func (liveWinOps) DiskFreeBytes(path string) (int64, error) { return winsys.DiskFreeBytes(path) }

func (liveWinOps) ACLText(path string) (string, error) { return winsys.ACLText(path) }

func (liveWinOps) OwnerSID(path string) (string, error) { return winsys.OwnerSID(path) }

func (liveWinOps) OSVersion() string { return winsys.OSVersion() }

func (liveWinOps) ComputerNames() (string, string, error) { return winsys.ComputerNames() }

func (liveWinOps) LocalIPv4s() ([]net.IP, error) { return winsys.LocalIPv4s() }

func (liveWinOps) DHCPEnabled(ip net.IP) (bool, error) { return winsys.DHCPEnabled(ip) }

// liveHostProbe is the production doctor.HostProbe. Every read is delegated to winsys and changes nothing.
type liveHostProbe struct{}

var _ doctor.HostProbe = liveHostProbe{}

func (liveHostProbe) IsDomainController(ctx context.Context) (bool, error) {
	return winsys.IsDomainController(ctx)
}

func (liveHostProbe) TimeServiceStatus(ctx context.Context) (winsys.TimeServiceStatus, error) {
	return winsys.QueryTimeServiceStatus(ctx)
}

func (liveHostProbe) VolumeOf(path string) (winsys.VolumeInfo, error) { return winsys.VolumeOf(path) }

func (liveHostProbe) ShadowStorage(ctx context.Context, volume string) ([]winsys.ShadowStorageInfo, error) {
	return winsys.VSS{}.ShadowStorage(ctx, volume)
}

func (liveHostProbe) DiskSpace(path string) (int64, int64, error) { return winsys.DiskSpace(path) }

func (liveHostProbe) ADPaths() (winsys.ADPaths, error) { return winsys.ReadADPaths() }

func (liveHostProbe) LongPathsEnabled() (bool, error) { return winsys.LongPathsEnabled() }
