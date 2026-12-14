package setup

// Install-time checks and the dashboard passwords from the answers file (phase G tasks 2-4).

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os/user"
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
	noAdminPassword = "No dashboard Admin password is set. Run `aam set-password admin`."
)

// cloudFaultClasses names what the admin has to fix for each cloud check fault code (P197).
var cloudFaultClasses = map[string]string{
	faults.CodeCLD01:  "network (AAM Backup cannot connect to Google Cloud)",
	faults.CodeCLD02:  "network/TLS (a firewall or an antivirus program blocks the secure connection)",
	faults.CodeCLD03:  "key (Google Cloud does not accept the login)",
	faults.CodeCLD04:  "key (missing or not valid)",
	faults.CodeCLD05:  "cloud storage permission (the key can lack the right to write in the cloud storage)",
	faults.CodeCLD06:  "cloud storage (does not exist)",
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
		"!!! To fix it, correct the key or the cloud storage name in an answers file and run `aam install --answers <file>` again. Or fix it in the dashboard (it shows the problem).\n\n"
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

// setDashboardPasswords stores the answers' dashboard passwords with the rules of `aam set-password`:
// password.CheckNew (already applied by Validate), not the user's name, the Admin and the User login must
// differ (also from the other one's stored password), and the hash is password.Hash. admin_password makes or
// resets the Admin; viewer_password (deprecated) makes or resets the user "User" and its old login. Every
// change is in the audit log (actor setup). No password or hash is returned or logged. A missing admin
// password is not an error: the step says how to set it.
func setDashboardPasswords(ctx context.Context, db *store.DB, ans Answers) ([]StepResult, error) {
	by := store.Actor{Kind: store.ActorSetup, Name: setupUser()}
	// hashNew checks pw against name and against the stored hash of other ("" = no check) and hashes it.
	hashNew := func(pw, name, other string) (string, error) {
		if err := password.CheckNotName(pw, name); err != nil {
			return "", err
		}
		if other != "" {
			otherHash, _, err := db.GetSetting(ctx, other)
			if err != nil {
				return "", err
			}
			if otherHash != "" {
				same, err := password.Verify(otherHash, pw)
				if err != nil {
					return "", err
				}
				if same {
					return "", errors.New("the Admin password and the User password must not be the same")
				}
			}
		}
		return password.Hash(pw, rand.Reader)
	}

	adminName := strings.TrimSpace(ans.AdminName)
	admin, err := db.ActiveAdmin(ctx)
	hasAdmin := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	var done []string
	var extra []StepResult
	switch {
	case ans.AdminPassword != "":
		name := adminName
		if name == "" && hasAdmin {
			name = admin.Name
		} else if name == "" {
			name = store.DefaultAdminName
		}
		// A viewer password in the same answers replaces the stored one below; Validate made the two differ.
		other := store.KeyViewerHash
		if ans.ViewerPassword != "" {
			other = ""
		}
		h, err := hashNew(ans.AdminPassword, name, other)
		if err != nil {
			return nil, fmt.Errorf("admin_password: %w", err)
		}
		if err := db.Write(ctx, func(tx *store.Tx) error {
			_, err := tx.SaveAdmin(ctx, adminName, h, by)
			return err
		}); err != nil {
			return nil, fmt.Errorf("admin_password: %w", err)
		}
		done = append(done, "admin")
		if adminName != "" {
			extra = append(extra, StepResult{Name: "admin_name", State: "done", Detail: adminName})
		}
	case adminName != "" && hasAdmin:
		if err := db.RenameUser(ctx, admin.ID, adminName, by); err != nil {
			return nil, fmt.Errorf("admin_name: %w", err)
		}
		extra = append(extra, StepResult{Name: "admin_name", State: "done", Detail: adminName})
	case adminName != "":
		extra = append(extra, StepResult{Name: "admin_name", State: "skipped", Detail: "There is no Admin. Give admin_password too."})
	}

	if ans.ViewerPassword != "" {
		h, err := hashNew(ans.ViewerPassword, store.DefaultUserName, store.KeyAdminHash)
		if err != nil {
			return nil, fmt.Errorf("viewer_password: %w", err)
		}
		if err := db.Write(ctx, func(tx *store.Tx) error { return saveDefaultUser(ctx, tx, h, by) }); err != nil {
			return nil, fmt.Errorf("viewer_password: %w", err)
		}
		done = append(done, "viewer")
		extra = append(extra, StepResult{Name: "viewer_password", State: "deprecated",
			Detail: "viewer_password is deprecated. The Admin makes and resets users on the Users page."})
	}

	adminHash, _, err := db.GetSetting(ctx, store.KeyAdminHash)
	if err != nil {
		return nil, err
	}
	step := StepResult{Name: "dashboard_password", State: "done", Detail: strings.Join(done, ", ") + " set"}
	switch {
	case adminHash == "":
		step = StepResult{Name: "dashboard_password", State: "skipped", Detail: noAdminPassword}
	case len(done) == 0:
		step = StepResult{Name: "dashboard_password", State: "unchanged"}
	}
	return append([]StepResult{step}, extra...), nil
}

// saveDefaultUser makes or resets the user "User" and gives the old User login (settings viewer_hash) its hash.
func saveDefaultUser(ctx context.Context, tx *store.Tx, hash string, by store.Actor) error {
	u, err := tx.UserByNameKey(ctx, store.DefaultUserName)
	switch {
	case errors.Is(err, store.ErrNotFound):
		_, err = tx.CreateUser(ctx, store.NewUser{Name: store.DefaultUserName, Role: store.RoleUser, Hash: hash}, by)
	case err != nil:
	case u.Role != store.RoleUser:
		return errors.New(`the Admin has the name "User", so there can be no user "User"`)
	default:
		err = tx.SetUserPassword(ctx, u.ID, hash, false, by)
	}
	if err != nil {
		return err
	}
	return tx.SetSetting(ctx, store.KeyViewerHash, hash)
}

// setupUser is the Windows account that runs the installer, for the audit log.
func setupUser() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return "unknown"
}
