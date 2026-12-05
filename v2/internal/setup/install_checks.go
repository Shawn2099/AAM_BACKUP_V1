package setup

// Install-time checks and the dashboard passwords from the answers file (phase G tasks 2-4).

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"aam/internal/applog"
	"aam/internal/cloud"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/lab"
	"aam/internal/notify"
	"aam/internal/password"
	"aam/internal/secrets"
	"aam/internal/store"
)

// Report lines of the install checks. They name no credential.
const (
	probesHeader   = "Install checks (for information only. A failed check does not stop the install. P197):\n"
	probesAsAnswer = "NOTE: Setup wrote config.toml with your answers. It did not use the NAS check results above. " +
		"To fix a NAS problem, use the dashboard Settings or run `aam doctor`. If a check finds a value (for example the NAS MAC " +
		"address), setup prints it. Type it in the dashboard Settings. Setup does not write it to config.toml.\n"
	// P198: the checks run as the person installing, which is not the identity the service runs as.
	probesIdentity = "NOTE: These checks ran as the administrator who started the install. They did not run as AAM Backup (Local System). " +
		"`aam doctor` checks as AAM Backup.\n"
	noAdminPassword = "No dashboard admin password is set. Run `aam set-password admin`."
)

// cloudFaultClasses names what the admin has to fix for each cloud check fault code (P197).
var cloudFaultClasses = map[string]string{
	faults.CodeCLD01:  "network (AAM Backup cannot connect to Google Cloud)",
	faults.CodeCLD02:  "network/TLS (a firewall or an antivirus program blocks the secure connection)",
	faults.CodeCLD03:  "key (Google Cloud does not accept the login)",
	faults.CodeCLD04:  "key (missing or not valid)",
	faults.CodeCLD05:  "bucket permission (the key can lack the right to write in the bucket)",
	faults.CodeCLD06:  "bucket (does not exist)",
	faults.CodeCLD07:  "Google Cloud account or quota",
	faults.CodeTOOL03: "rclone is missing (the backup tool cannot start)",
}

// cloudFaultClass is the fault class of code, for the install report.
func cloudFaultClass(code string) string {
	if c, ok := cloudFaultClasses[code]; ok {
		return c
	}
	return "cloud check"
}

// cloudWarning is the prominent block of the report for a failed cloud check.
func cloudWarning(code string) string {
	return "\n!!! WARNING: the Google Cloud check FAILED (" + code + ": " + cloudFaultClass(code) + ").\n" +
		"!!! The install continued. Setup made config.toml, the database, the Windows service and the task. AAM Backup does not copy files to the cloud until you fix this.\n" +
		"!!! To fix it, correct the key or the bucket in an answers file and run `aam install --answers <file>` again. Or fix it in the dashboard (it shows the problem).\n\n"
}

// runInstallProbes runs the NAS and cloud probes on the answers and the stored secrets. cloudFault is the
// cloud probe's fault code, "" when the cloud check passed. ran is false when the probes were skipped.
// Nothing stops the install (P197): a cloud fault is a prominent warning and a dashboard incident, every NAS
// result is a warning, and nothing the probes find is written to config. out is the report section.
func runInstallProbes(ctx context.Context, d Deps, ans Answers, cfg *config.Config) (step StepResult, out, cloudFault string, ran bool) {
	if lab.Active() != nil {
		// A lab build's cloud is a local stand-in that setup cannot build (app owns it), and its NAS is a lab
		// share: the lab's own oracles check both.
		return StepResult{Name: "probes", State: "skipped", Detail: "lab build"}, "", "", false
	}
	if d.Secrets == nil {
		return StepResult{Name: "probes", State: "skipped", Detail: "no secrets store"}, "", "", false
	}
	run := d.Probes
	if run == nil {
		run = RunProbes
	}
	sec := d.Secrets
	pd := ProbeDeps{
		Now:        d.Now,
		RcloneExe:  d.Paths.RcloneExe(),
		Proxy:      cfg.Network.Proxy,
		SaveSecret: func(name, value string) error { _, err := sec.Set(name, []byte(value)); return err },
		Log:        applog.Discard(),
	}
	in := ProbeInput{
		NASEnabled: cfg.NAS != nil,
		GCS: cloud.New(cloud.Options{
			Bucket: cfg.Cloud.Bucket, Prefix: cfg.Cloud.Prefix, SourceMode: cfg.Source.Mode, Secrets: sec, Log: pd.Log,
		}),
		ScratchDir: d.Paths.RunDir(),
	}
	if n := cfg.NAS; n != nil {
		// The NAS values come from the merged config, not the answers: a re-run's answers may hold only the
		// keys it changes (B1). The password is the answers' one, else the stored one, so a probe that adopts
		// the NAS user stores the same password again and never an empty one.
		in.NASPath, in.NASUser, in.ShutdownAfterBackup = n.Path, n.Username, n.ShutdownAfterBackup
		if n.WOL.Enabled {
			in.WoLMAC = n.WOL.MAC
		}
		in.NASPassword = ans.NASPassword
		if in.NASPassword == "" && in.NASUser != "" {
			in.NASPassword, _ = sec.Get(secrets.NameNASPassword)
		}
	}
	r := run(ctx, pd, in)

	lines := installProbeLines(r)
	var sb strings.Builder
	sb.WriteString(probesHeader)
	sb.WriteString(lines)
	sb.WriteString(probesIdentity)
	if in.NASEnabled {
		sb.WriteString(probesAsAnswer)
	}
	if r.CloudFailed {
		sb.WriteString(cloudWarning(r.GCS.Fault))
		return StepResult{Name: "probes", State: "warning", Detail: "cloud check FAILED " + r.GCS.Fault + ": " + cloudFaultClass(r.GCS.Fault)},
			sb.String(), r.GCS.Fault, true
	}
	detail := fmt.Sprintf("cloud ok, %d warnings", strings.Count("\n"+lines, "\nWARN "))
	return StepResult{Name: "probes", State: "done", Detail: detail}, sb.String(), "", true
}

// installIncidentJob marks the incident rows an install raised.
const installIncidentJob = "install"

// recordCloudCheck makes the cloud check result visible on the dashboard (P197): a failed check opens the
// cloud fault's incident under the key the app uses for the same fault, so the dashboard lists it, the notifier
// mails it and the first good cloud run closes it; a passing check closes one an earlier install opened. It
// writes the incidents table only.
func recordCloudCheck(ctx context.Context, db *store.DB, fault string, now time.Time) {
	target := "cloud"
	open, err := db.OpenIncidents(ctx, &target)
	if err != nil {
		return
	}
	if fault == "" {
		for _, inc := range open {
			if inc.Job == installIncidentJob {
				_, _ = db.CloseOpenIncident(ctx, inc.Key, now, "install_check_ok")
			}
		}
		return
	}
	f, ok := faults.Lookup(fault)
	if !ok {
		return
	}
	key := notify.IncidentKey(f.Class, target, "", fault, "")
	for _, inc := range open {
		if inc.Key == key {
			return
		}
	}
	_ = db.PutIncident(ctx, store.Incident{
		Key: key, Class: f.Class, Kind: string(f.Kind), Critical: f.Critical, FaultCode: fault,
		Target: target, Job: installIncidentJob, OpenedAt: now, DetailJSON: `{"target":"cloud"}`,
	})
}

// installProbeLines is the probe report with every FAIL line that is not the cloud fault turned into a
// WARN: at install the NAS is advisory, so only the cloud check may fail.
func installProbeLines(r ProbeReport) string {
	cloudFail := ""
	if r.CloudFailed {
		cloudFail = "FAIL " + r.GCS.Fault + ":"
	}
	var sb strings.Builder
	for _, line := range strings.SplitAfter(r.Report, "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "FAIL ") && (cloudFail == "" || !strings.HasPrefix(line, cloudFail)) {
			line = "WARN " + strings.TrimPrefix(line, "FAIL ")
		}
		sb.WriteString(line)
	}
	return sb.String()
}

// setDashboardPasswords stores the hashes of the answers' dashboard passwords with the rules of
// `aam set-password`: password.CheckNew (already applied by Validate), admin and viewer must differ (also
// from the other role's stored password), and the hash is password.Hash. No password or hash is returned
// or logged. A missing admin password is not an error: the step says how to set it.
func setDashboardPasswords(ctx context.Context, db *store.DB, ans Answers) (StepResult, error) {
	// set stores pw's hash under key after checking it against the stored hash of other ("" = no check).
	set := func(pw, key, other string) error {
		otherHash := ""
		if other != "" {
			var err error
			if otherHash, _, err = db.GetSetting(ctx, other); err != nil {
				return err
			}
		}
		if otherHash != "" {
			same, err := password.Verify(otherHash, pw)
			if err != nil {
				return err
			}
			if same {
				return errors.New("the admin password and the viewer password must not be the same")
			}
		}
		h, err := password.Hash(pw, rand.Reader)
		if err != nil {
			return err
		}
		return db.SetSetting(ctx, key, h)
	}
	var done []string
	if ans.AdminPassword != "" {
		// A viewer password in the same answers replaces the stored one below; Validate made the two differ.
		other := store.KeyViewerHash
		if ans.ViewerPassword != "" {
			other = ""
		}
		if err := set(ans.AdminPassword, store.KeyAdminHash, other); err != nil {
			return StepResult{}, fmt.Errorf("admin_password: %w", err)
		}
		done = append(done, "admin")
	}
	if ans.ViewerPassword != "" {
		if err := set(ans.ViewerPassword, store.KeyViewerHash, store.KeyAdminHash); err != nil {
			return StepResult{}, fmt.Errorf("viewer_password: %w", err)
		}
		done = append(done, "viewer")
	}
	adminHash, _, err := db.GetSetting(ctx, store.KeyAdminHash)
	if err != nil {
		return StepResult{}, err
	}
	switch {
	case adminHash == "":
		return StepResult{Name: "dashboard_password", State: "skipped", Detail: noAdminPassword}, nil
	case len(done) == 0:
		return StepResult{Name: "dashboard_password", State: "unchanged"}, nil
	default:
		return StepResult{Name: "dashboard_password", State: "done", Detail: strings.Join(done, ", ") + " set"}, nil
	}
}
