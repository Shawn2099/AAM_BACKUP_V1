package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

// Prompter does the console questions. Every question has a default.
type Prompter struct {
	In  *bufio.Reader
	Out io.Writer
	Yes bool // take every default without asking
	// ReadSecret reads one line without showing it. When nil, AskSecret reads a normal line.
	ReadSecret func() (string, error)
}

// AskSecret asks for a secret. It needs a person: -yes cannot answer it.
func (p *Prompter) AskSecret(q string) (string, error) {
	if p.Yes {
		return "", errors.New("A secret cannot be given with -yes.")
	}
	fmt.Fprintf(p.Out, "%s: ", q)
	if p.ReadSecret != nil {
		s, err := p.ReadSecret()
		fmt.Fprintln(p.Out)
		return strings.TrimSpace(s), err
	}
	line, err := p.In.ReadString('\n')
	if err != nil && line == "" {
		return "", ErrEOF
	}
	return strings.TrimSpace(line), nil
}

func NewPrompter(in io.Reader, out io.Writer) *Prompter {
	return &Prompter{In: bufio.NewReader(in), Out: out}
}

var ErrEOF = errors.New("The input ended. Run the program again.")

// Ask shows a question and returns the answer, or the default on Enter.
func (p *Prompter) Ask(q, def string) (string, error) {
	if p.Yes {
		fmt.Fprintf(p.Out, "%s [%s] (default used)\n", q, def)
		return def, nil
	}
	if def != "" {
		fmt.Fprintf(p.Out, "%s [%s]: ", q, def)
	} else {
		fmt.Fprintf(p.Out, "%s: ", q)
	}
	line, err := p.In.ReadString('\n')
	if err != nil && line == "" {
		return "", ErrEOF
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def, nil
	}
	return line, nil
}

// AskValid asks until the validator accepts the answer.
func (p *Prompter) AskValid(q, def string, validate func(string) error) (string, error) {
	for {
		a, err := p.Ask(q, def)
		if err != nil {
			return "", err
		}
		if verr := validate(a); verr != nil {
			fmt.Fprintln(p.Out, "  "+verr.Error())
			if p.Yes {
				return "", verr
			}
			continue
		}
		return a, nil
	}
}

func (p *Prompter) AskInt(q string, def int, name string, min int) (int, error) {
	a, err := p.AskValid(q, strconv.Itoa(def), func(s string) error {
		n, e := strconv.Atoi(s)
		if e != nil {
			return fmt.Errorf("%s must be a whole number.", name)
		}
		return ValidateDays(name, n, min)
	})
	if err != nil {
		return 0, err
	}
	n, _ := strconv.Atoi(a)
	return n, nil
}

// Choose shows a numbered list. Enter picks def (1-based). Returns 0-based.
func (p *Prompter) Choose(q string, opts []string, def int) (int, error) {
	fmt.Fprintln(p.Out, q)
	for i, o := range opts {
		fmt.Fprintf(p.Out, "  %d. %s\n", i+1, o)
	}
	a, err := p.AskValid("Number", strconv.Itoa(def), func(s string) error {
		n, e := strconv.Atoi(s)
		if e != nil || n < 1 || n > len(opts) {
			return fmt.Errorf("Type a number from 1 to %d.", len(opts))
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	n, _ := strconv.Atoi(a)
	return n - 1, nil
}

type Defaults struct {
	Firm, Project, Bucket, Location, Prefix, SAName, KeyPath string
	OutDir                                                   string                 // folder for the key and summary
	Suffix                                                   string                 // random suffix, fixed in tests
	Guide                                                    *Guide                 // sends the person to a Google page; nil in tests
	ProbeDir                                                 func(dir string) error // checks that a key file can be saved in the folder; nil in tests
}

const noBilling = `There is no billing account that you can use.
Google Cloud Storage needs billing. Do this first, in a browser, signed in as the client:
  1. Open https://console.cloud.google.com/billing
  2. Press "Add billing account" (or "Create account"). Choose the country India.
  3. Add a payment method (card or UPI autopay). Finish the steps.
  4. Run AAM Cloud Setup again.
If the console says you cannot add billing, the account may be a child account. Ask support.`

// GatherPlan asks the questions. When cloud is nil (dry run) it does not list
// projects or billing accounts, and does not check the cloud storage name.
func GatherPlan(ctx context.Context, p *Prompter, cloud Cloud, d Defaults) (Plan, error) {
	var pl Plan
	var err error
	suffix := d.Suffix
	if suffix == "" {
		suffix = RandSuffix(6)
	}
	fmt.Fprint(p.Out, "Press Enter to use the answer in [brackets].\n\n")

	pl.Firm, err = p.AskValid("Firm name (the client's firm)", d.Firm, ValidateFirm)
	if err != nil {
		return pl, err
	}
	pl.Firm = strings.TrimSpace(pl.Firm)

	// Project
	pl.NewProject = true
	pl.ProjectName = ProjectDisplayName(pl.Firm)
	pl.ProjectID = nz(d.Project, SuggestProjectID(pl.Firm, suffix))
	if cloud != nil {
		projs, lerr := cloud.ListProjects(ctx)
		if lerr != nil {
			fmt.Fprintln(p.Out, "  I cannot list your projects: "+errText(lerr)+"\n  I will make a new project.")
		} else if len(projs) > 0 {
			opts := []string{fmt.Sprintf("Make a new project named %q", pl.ProjectName)}
			for _, pr := range projs {
				opts = append(opts, fmt.Sprintf("Use the existing project %s (%s)", pr.Name, pr.ID))
			}
			i, cerr := p.Choose("Which project?", opts, 1)
			if cerr != nil {
				return pl, cerr
			}
			if i > 0 {
				pl.NewProject = false
				pl.ProjectID = projs[i-1].ID
				pl.ProjectName = projs[i-1].Name
			}
		}
	}
	if pl.NewProject {
		pl.ProjectID, err = p.AskValid("Project ID for the new project", pl.ProjectID, ValidateProjectID)
		if err != nil {
			return pl, err
		}
	}

	// Billing
	if cloud != nil {
		accts, berr := Preflight(ctx, d.Guide, cloud)
		if berr != nil {
			return pl, berr
		}
		opts := make([]string, len(accts))
		for i, a := range accts {
			opts[i] = fmt.Sprintf("%s (%s)", a.Display, strings.TrimPrefix(a.Name, "billingAccounts/"))
		}
		i, cerr := p.Choose("Which billing account pays for the storage?", opts, 1)
		if cerr != nil {
			return pl, cerr
		}
		pl.BillingName, pl.BillingDesc = accts[i].Name, opts[i]
	} else {
		pl.BillingDesc = "(you choose from your list when the program runs)"
	}

	// Location
	locOpts := make([]string, len(Locations))
	for i, l := range Locations {
		locOpts[i] = fmt.Sprintf("%s (%s)", l, LocationNames[l])
	}
	locOpts = append(locOpts, "Another location (you type it)")
	li, err := p.Choose("Where is the cloud storage?", locOpts, 1)
	if err != nil {
		return pl, err
	}
	if li < len(Locations) {
		pl.Location = Locations[li]
	} else {
		pl.Location, err = p.AskValid("Location", "", ValidateLocation)
		if err != nil {
			return pl, err
		}
		pl.Location = strings.ToLower(pl.Location)
	}

	// Bucket
	sugg := nz(d.Bucket, SuggestBucket(pl.Firm, suffix))
	for {
		pl.Bucket, err = p.AskValid("Cloud storage name", sugg, ValidateBucket)
		if err != nil {
			return pl, err
		}
		if cloud == nil {
			break
		}
		av, aerr := cloud.BucketAvailable(ctx, pl.Bucket)
		if aerr != nil {
			fmt.Fprintln(p.Out, "  I could not check if the name is free ("+errText(aerr)+"). I will try it.")
			break
		}
		if av == BucketTaken {
			fmt.Fprintln(p.Out, "  This cloud storage name is used by someone else. Type another name.")
			sugg = SuggestBucket(pl.Firm, RandSuffix(6))
			if p.Yes {
				return pl, errors.New("The cloud storage name is already used.")
			}
			continue
		}
		if av == BucketMine {
			fmt.Fprintln(p.Out, "  This cloud storage already exists and you can use it. The program will check its settings.")
		}
		break
	}

	pl.Prefix, err = p.AskValid("Folder In The Cloud Storage (leave empty for none)", d.Prefix, ValidatePrefix)
	if err != nil {
		return pl, err
	}

	// Retention
	r := DefaultRetention()
	if r.ColdlineAfterNoncurrentDays, err = p.AskInt("Days before old versions go to Coldline", r.ColdlineAfterNoncurrentDays, "Days before old versions go to Coldline", 1); err != nil {
		return pl, err
	}
	if r.KeepNewerVersions, err = p.AskInt("Newer versions to keep (an old version is deleted when this many newer ones exist)", r.KeepNewerVersions, "Newer versions to keep", 1); err != nil {
		return pl, err
	}
	if r.DeleteNoncurrentAfterDays, err = p.AskInt("Days before old versions are deleted", r.DeleteNoncurrentAfterDays, "Days before old versions are deleted", 1); err != nil {
		return pl, err
	}
	if r.ArchiveAfterAgeDays, err = p.AskInt("Days before objects go to Archive", r.ArchiveAfterAgeDays, "Days before objects go to Archive", 1); err != nil {
		return pl, err
	}
	if r.AbortUploadsAfterDays, err = p.AskInt("Days before unfinished uploads stop", r.AbortUploadsAfterDays, "Days before unfinished uploads stop", 1); err != nil {
		return pl, err
	}
	if verr := r.Validate(); verr != nil {
		return pl, verr
	}
	pl.Ret = r

	pl.SAName, err = p.AskValid("Service account name", nz(d.SAName, "aam-backup"), ValidateSAName)
	if err != nil {
		return pl, err
	}

	slug := Slug(pl.Firm)
	pl.KeyPath, err = p.AskValid("Where to save the key file", nz(d.KeyPath, filepath.Join(d.OutDir, slug+"-aam-key.json")), func(s string) error {
		if !strings.HasSuffix(strings.ToLower(s), ".json") {
			return errors.New("The key file name must end with .json.")
		}
		if d.ProbeDir != nil {
			if perr := d.ProbeDir(filepath.Dir(s)); perr != nil {
				return OutputFolderError(filepath.Dir(s), perr)
			}
		}
		return nil
	})
	if err != nil {
		return pl, err
	}
	pl.SummaryPath = filepath.Join(filepath.Dir(pl.KeyPath), slug+"-aam-setup-summary.txt")
	return pl, nil
}
