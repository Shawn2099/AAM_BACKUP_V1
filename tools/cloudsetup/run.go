package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type StepResult struct {
	Name   string
	Passed bool
	Detail string
}

type Result struct {
	Steps    []StepResult
	OK       bool
	KeySaved bool
	Email    string
	Failure  string // plain explanation for the person, empty if OK
}

type Runner struct {
	Cloud   Cloud
	Store   StoreFactory
	Write   FileWriter
	Out     io.Writer
	Sleep   func(time.Duration)
	Retries int           // tries for the steps that wait for Google to catch up
	Delay   time.Duration // wait between tries
	Now     func() time.Time
}

func (r *Runner) say(format string, a ...any) { fmt.Fprintf(r.Out, format+"\n", a...) }

func (r *Runner) retry(fn func() error) error {
	var err error
	for i := 0; i < r.Retries; i++ {
		if err = fn(); err == nil {
			return nil
		}
		if i < r.Retries-1 {
			r.Sleep(r.Delay)
		}
	}
	return err
}

// PlanLines describes the plan. It is used for -dry-run and before the run.
func PlanLines(p Plan) []string {
	proj := "Use the existing project " + p.ProjectID + "."
	if p.NewProject {
		proj = fmt.Sprintf("Create the project %q (ID %s), or use it if it is already there.", p.ProjectName, p.ProjectID)
	}
	billing := "Link the billing account: " + nz(p.BillingDesc, "(chosen when the program runs)") + "."
	folder := "(the bucket root)"
	if p.Prefix != "" {
		folder = p.Prefix
	}
	r := p.Ret
	return []string{
		"1. " + proj,
		"2. " + billing,
		"3. Turn on the services: " + strings.Join(RequiredServices, ", ") + ".",
		fmt.Sprintf("4. Create the bucket %s in %s: uniform access, public access blocked, versioning on, soft delete off.", p.Bucket, p.Location),
		fmt.Sprintf("   Lifecycle: old versions to Coldline after %d day(s); keep %d newer version(s); delete old versions after %d days; Archive after %d days; stop unfinished uploads after %d days.",
			r.ColdlineAfterNoncurrentDays, r.KeepNewerVersions, r.DeleteNoncurrentAfterDays, r.ArchiveAfterAgeDays, r.AbortUploadsAfterDays),
		"5. Create the service account " + SAEmail(p.SAName, p.ProjectID) + ".",
		"6. Give it " + RoleObjectAdmin + " on the bucket " + p.Bucket + " only (no role on the project).",
		"7. Make a JSON key and save it to " + p.KeyPath + " (only your Windows user can read it).",
		"8. Check with the new key: list, write a test file, read it, delete it.",
		"Folder in the bucket for AAM Backup: " + folder,
	}
}

func nz(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// Run does the steps in order. A step that fails stops the run: the next
// steps need it. Every step can be run again.
func (r *Runner) Run(ctx context.Context, p Plan) Result {
	res := Result{}
	step := func(name string, fn func() (string, error)) bool {
		r.say("  %s ...", name)
		detail, err := fn()
		if err != nil {
			r.say("    Failed: %s", errText(err))
			res.Steps = append(res.Steps, StepResult{name, false, errText(err)})
			return false
		}
		r.say("    Passed%s", suffix(detail))
		res.Steps = append(res.Steps, StepResult{name, true, detail})
		return true
	}
	fail := func(msg string) Result { res.Failure = msg; return res }

	// 1 project
	if !step("Project", func() (string, error) {
		ok, err := r.Cloud.ProjectExists(ctx, p.ProjectID)
		if err != nil && !p.NewProject {
			return "", err
		}
		if ok {
			return "using " + p.ProjectID, nil
		}
		if !p.NewProject {
			return "", fmt.Errorf("The project %s was not found.", p.ProjectID)
		}
		if err := r.Cloud.CreateProject(ctx, p.ProjectID, p.ProjectName); err != nil {
			return "", err
		}
		return "created " + p.ProjectID, nil
	}) {
		return fail("The project could not be made or used. Nothing else was done. Fix the cause and run the program again.")
	}

	// 2 billing
	if !step("Billing", func() (string, error) {
		cur, err := r.Cloud.ProjectBilling(ctx, p.ProjectID)
		if err != nil {
			return "", err
		}
		if cur == p.BillingName {
			return "already linked", nil
		}
		if err := r.Cloud.LinkBilling(ctx, p.ProjectID, p.BillingName); err != nil {
			return "", err
		}
		return "linked " + nz(p.BillingDesc, p.BillingName), nil
	}) {
		return fail("Billing is not linked, so the storage service cannot start. The project stays. Add or fix billing in the Google Cloud console, then run the program again.")
	}

	// 3 services
	if !step("Services (storage, iam)", func() (string, error) {
		return "", r.retry(func() error { return r.Cloud.EnableServices(ctx, p.ProjectID, RequiredServices) })
	}) {
		return fail("The services could not be turned on. Billing is linked and the project stays. Run the program again.")
	}

	// 4 bucket
	if !step("Bucket", func() (string, error) {
		var created bool
		err := r.retry(func() error {
			var e error
			created, e = r.Cloud.EnsureBucket(ctx, p.ProjectID, BucketSpec{p.Bucket, p.Location, p.Ret})
			return e
		})
		if err != nil {
			return "", err
		}
		if created {
			return "created " + p.Bucket, nil
		}
		return "existed; settings checked and set", nil
	}) {
		return fail("The bucket is not ready. Earlier steps stay and are safe. Run the program again, or choose another bucket name.")
	}

	// 5 service account
	var email string
	if !step("Service account", func() (string, error) {
		e, created, err := r.Cloud.EnsureServiceAccount(ctx, p.ProjectID, p.SAName, "AAM Backup")
		if err != nil {
			return "", err
		}
		email = e
		if created {
			return "created " + e, nil
		}
		return "existed " + e, nil
	}) {
		return fail("The service account is not made. The bucket stays. Run the program again.")
	}
	res.Email = email

	// 6 role on bucket only
	if !step("Role on the bucket only", func() (string, error) {
		// A new service account can take a few seconds to be known.
		var changed bool
		err := r.retry(func() error {
			var e error
			changed, e = r.Cloud.GrantBucketRole(ctx, p.Bucket, "serviceAccount:"+email, RoleObjectAdmin)
			return e
		})
		if err != nil {
			return "", err
		}
		if changed {
			return RoleObjectAdmin + " granted on " + p.Bucket, nil
		}
		return "already granted", nil
	}) {
		return fail("The service account has no access to the bucket yet. Run the program again.")
	}

	// 7 key
	var keyJSON []byte
	keyBlocked := false
	if !step("Key file", func() (string, error) {
		k, err := r.Cloud.CreateKey(ctx, email)
		if err != nil {
			if IsKeyCreationBlocked(err) {
				keyBlocked = true
				return "", ErrKeyBlocked
			}
			return "", err
		}
		keyJSON = k
		if err := r.Write(p.KeyPath, k); err != nil {
			return "", fmt.Errorf("The key was made but the file could not be saved: %v. The key is lost. Delete it in the console (IAM and Admin, Service Accounts, Keys) and run the program again.", err)
		}
		return "saved to " + p.KeyPath, nil
	}) {
		if keyBlocked {
			return fail(KeyBlockedHelp(p))
		}
		return fail("The key file is not made. The project, bucket, service account and role stay and are correct. Run the program again to make the key.")
	}
	res.KeySaved = true

	// 8 check with the new key
	if !step("Check with the new key", func() (string, error) {
		return r.check(ctx, p, keyJSON)
	}) {
		return fail("Everything was made, but the check with the key failed. Do not install yet. Read the message above, wait one minute and run the program again (it makes a new key).")
	}
	res.OK = true
	return res
}

func (r *Runner) check(ctx context.Context, p Plan, key []byte) (string, error) {
	// A new key and a new role need a short time to work everywhere.
	var store ObjectStore
	if err := r.retry(func() error {
		s, err := r.Store(ctx, key, p.Bucket, p.Prefix)
		if err != nil {
			return err
		}
		if err := s.List(ctx); err != nil {
			return fmt.Errorf("list: %w", err)
		}
		store = s
		return nil
	}); err != nil {
		return "", err
	}
	r.say("    list: Passed")
	name := "aam-cloudsetup-test-" + RandSuffix(8) + ".txt"
	if p.Prefix != "" {
		name = p.Prefix + "/" + name
	}
	want := []byte("AAM Cloud Setup test " + r.Now().UTC().Format(time.RFC3339))
	gen, err := store.Write(ctx, name, want)
	if err != nil {
		return "", fmt.Errorf("write: %w", err)
	}
	r.say("    write: Passed")
	got, err := store.Read(ctx, name)
	if err != nil {
		_ = store.Delete(ctx, name, gen)
		return "", fmt.Errorf("read: %w", err)
	}
	if string(got) != string(want) {
		_ = store.Delete(ctx, name, gen)
		return "", errors.New("read: the data read is not the data written")
	}
	r.say("    read: Passed")
	if err := store.Delete(ctx, name, gen); err != nil {
		return "", fmt.Errorf("delete: %w", err)
	}
	r.say("    delete: Passed")
	return "", nil
}

func KeyBlockedHelp(p Plan) string {
	return `Your Google organization blocks service account keys.
What was done is correct and stays: project ` + p.ProjectID + `, bucket ` + p.Bucket + `, service account ` + SAEmail(p.SAName, p.ProjectID) + `.
What to do:
  1. Ask the Google administrator of the organization to allow key creation for this project:
     Organization policies, "Disable service account key creation" (iam.disableServiceAccountKeyCreation),
     set to Not enforced for project ` + p.ProjectID + `. The administrator needs the role Organization Policy Administrator.
  2. Run this program again with the same answers. It will reuse everything and only make the key.`
}

func errText(err error) string {
	s := err.Error()
	// Never show key or token material. Errors from Google do not carry it,
	// but cut very long texts.
	if len(s) > 600 {
		s = s[:600] + "..."
	}
	return s
}

func suffix(d string) string {
	if d == "" {
		return ""
	}
	return " (" + d + ")"
}

// Summary text with no secrets.
func SummaryText(p Plan, res Result, when time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "AAM Cloud Setup summary\r\nDate: %s\r\nFirm: %s\r\n\r\n", when.Format("2006-01-02 15:04 MST"), p.Firm)
	fmt.Fprintf(&b, "Google Cloud project ID: %s\r\nBilling account: %s\r\nLocation: %s\r\nService account: %s\r\n\r\n",
		p.ProjectID, nz(p.BillingDesc, p.BillingName), p.Location, SAEmail(p.SAName, p.ProjectID))
	status := "READY"
	if !res.OK {
		status = "NOT READY: " + res.Failure
	}
	fmt.Fprintf(&b, "Status: %s\r\n\r\nValues for the AAM Backup installer:\r\n", status)
	b.WriteString(InstallerValues(p))
	b.WriteString("\r\nSteps:\r\n")
	for _, s := range res.Steps {
		st := "Passed"
		if !s.Passed {
			st = "Failed"
		}
		fmt.Fprintf(&b, "  %s: %s %s\r\n", s.Name, st, s.Detail)
	}
	b.WriteString("\r\nThe key file is secret. It is not in this summary.\r\n")
	return b.String()
}

func InstallerValues(p Plan) string {
	folder := p.Prefix
	if folder == "" {
		folder = "(leave empty)"
	}
	return fmt.Sprintf("  Cloud Bucket Name:           %s\r\n  Folder inside the bucket:    %s\r\n  Cloud key file:              %s\r\n", p.Bucket, folder, p.KeyPath)
}

// SaveSummary writes the summary next to the key file.
func SaveSummary(p Plan, res Result, when time.Time) error {
	if err := os.MkdirAll(filepath.Dir(p.SummaryPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p.SummaryPath, []byte(SummaryText(p, res, when)), 0o644)
}
