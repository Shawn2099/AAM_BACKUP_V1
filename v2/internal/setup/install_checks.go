package setup

// Install-time checks and the dashboard passwords from the answers file (phase G tasks 2-4).

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"aam/internal/applog"
	"aam/internal/cloud"
	"aam/internal/config"
	"aam/internal/lab"
	"aam/internal/password"
	"aam/internal/store"
)

// Report lines of the install checks. They name no credential.
const (
	probesHeader   = "Install checks (advisory, except that the cloud check must pass):\n"
	probesAsAnswer = "NOTE config.toml is written as answered; the NAS check results above are not applied to it. " +
		"Fix a NAS problem in the dashboard Settings or run `aam doctor`.\n"
	probesIdentity = "NOTE the NAS checks ran as the administrator running install, not as the service (Local System); " +
		"`aam doctor` checks the NAS as the service sees it.\n"
	probesCloudStop = "Nothing else was installed: no config.toml, database, service or task. " +
		"Correct the Google Cloud key or bucket in the answers and run install again.\n"
	noAdminPassword = "no dashboard admin password is set; run `aam set-password admin`"
)

// runInstallProbes runs the NAS and cloud probes on the answers and the stored secrets. ok is false only
// when the cloud probe found a fault (fail closed: the cloud target is mandatory). Every NAS result is a
// warning: a NAS that is off, unreachable or refusing does not fail the install, and nothing the probes find
// is written to config. out is the report section (empty when the probes were skipped).
func runInstallProbes(ctx context.Context, d Deps, ans Answers, cfg *config.Config) (StepResult, string, bool) {
	if lab.Active() != nil {
		// A lab build's cloud is a local stand-in that setup cannot build (app owns it), and its NAS is a lab
		// share: the lab's own oracles check both.
		return StepResult{Name: "probes", State: "skipped", Detail: "lab build"}, "", true
	}
	if d.Secrets == nil {
		return StepResult{Name: "probes", State: "skipped", Detail: "no secrets store"}, "", true
	}
	run := d.Probes
	if run == nil {
		run = RunProbes
	}
	sec := d.Secrets
	pd := ProbeDeps{
		Now:        d.Now,
		RcloneExe:  d.Paths.RcloneExe(),
		SaveSecret: func(name, value string) error { _, err := sec.Set(name, []byte(value)); return err },
		Log:        applog.Discard(),
	}
	in := ProbeInput{
		NASEnabled:          cfg.NAS != nil,
		NASPath:             ans.NASPath,
		NASUser:             ans.NASUsername,
		NASPassword:         ans.NASPassword,
		WoLMAC:              ans.NASWakeMAC,
		ShutdownAfterBackup: ans.NASShutdownAfterBackup,
		GCS: cloud.New(cloud.Options{
			Bucket: cfg.Cloud.Bucket, Prefix: cfg.Cloud.Prefix, SourceMode: cfg.Source.Mode, Secrets: sec, Log: pd.Log,
		}),
		ScratchDir: d.Paths.RunDir(),
	}
	r := run(ctx, pd, in)

	lines := installProbeLines(r)
	var sb strings.Builder
	sb.WriteString(probesHeader)
	sb.WriteString(lines)
	if in.NASEnabled {
		sb.WriteString(probesIdentity)
		sb.WriteString(probesAsAnswer)
	}
	if r.CloudFailed {
		sb.WriteString(probesCloudStop)
		return StepResult{Name: "probes", State: "failed", Detail: "cloud check " + r.GCS.Fault}, sb.String(), false
	}
	detail := fmt.Sprintf("cloud ok, %d warning(s)", strings.Count("\n"+lines, "\nWARN "))
	return StepResult{Name: "probes", State: "done", Detail: detail}, sb.String(), true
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
				return errors.New("the admin and viewer passwords must be different")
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
