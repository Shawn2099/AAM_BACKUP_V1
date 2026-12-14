package source

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/fy"
)

// fyReadmeName is the note written into an FY folder this call creates (03 s9 ReadmeFYName).
const fyReadmeName = "README_FY.txt"

// openReadme is the seam the README writer calls instead of os.OpenFile directly (GRD-224), so a
// test can make the README write fail. The README is opened with O_WRONLY|O_CREATE|O_EXCL.
var openReadme = os.OpenFile

// CreateResult is the outcome of CreateFYFolder (09 s3.2).
type CreateResult struct {
	Created       bool
	ReadmeWritten bool
	ReadmeErr     error
	// Name is the year's folder under parent: the existing match, or the folder just created.
	Name string
	// Others are further existing folders that match the same year (fy.PlanFolder); none is touched.
	Others []string
}

// CreateFYFolder makes sure parent holds a folder for year f, one level deep (09 s6.9, P17, P182).
// It first lists parent's direct subfolders: any folder that matches the year (fy.MatchFolder:
// capitals, spaces and the other small variations of P85) is used as it is and nothing is created.
// Only when none matches is a folder created, named in the style of the previous year's folder
// (fy.PlanFolder), with README_FY.txt inside. The parent is never created; a parent that cannot
// be listed is an error, never "no folder found". A non-folder entry (file, link, junction) that
// matches the year while no real folder does is ErrNotDir. A README failure is reported in
// ReadmeErr and is not an error of the call.
func CreateFYFolder(parent string, f fy.FY, now time.Time) (CreateResult, error) {
	pi, err := os.Lstat(parent)
	if err != nil {
		return CreateResult{}, fmt.Errorf("%w: %v", ErrParentMissing, err)
	}
	if !pi.IsDir() {
		return CreateResult{}, fmt.Errorf("%w: %q is not a directory", ErrParentMissing, parent)
	}

	entries, err := os.ReadDir(parent)
	if err != nil {
		return CreateResult{}, fmt.Errorf("%w: list %s: %v", ErrCreateFailed, parent, err)
	}
	var dirs []string
	notDir := ""
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
			continue
		}
		if y, ok := fy.MatchFolder(e.Name()); ok && y == f && notDir == "" {
			notDir = e.Name()
		}
	}
	plan := fy.PlanFolder(dirs, f)
	if plan.Exists {
		return CreateResult{Name: plan.Name, Others: plan.Others}, nil
	}
	if notDir != "" {
		return CreateResult{}, fmt.Errorf("%w: %s", ErrNotDir, filepath.Join(parent, notDir))
	}

	p := filepath.Join(parent, plan.Name)
	ci, err := os.Lstat(p)
	switch {
	case err == nil && ci.IsDir():
		return CreateResult{Name: plan.Name}, nil
	case err == nil:
		return CreateResult{}, fmt.Errorf("%w: %s", ErrNotDir, p)
	case !errors.Is(err, fs.ErrNotExist):
		return CreateResult{}, fmt.Errorf("%w: %v", ErrCreateFailed, err)
	}

	if err := os.Mkdir(p, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			// Created by someone else between the Lstat and the Mkdir: treat it like an existing folder.
			ci, lerr := os.Lstat(p)
			switch {
			case lerr == nil && ci.IsDir():
				return CreateResult{Name: plan.Name}, nil
			case lerr == nil:
				return CreateResult{}, fmt.Errorf("%w: %s", ErrNotDir, p)
			}
		}
		return CreateResult{}, fmt.Errorf("%w: %v", ErrCreateFailed, err)
	}

	res := CreateResult{Created: true, Name: plan.Name}
	res.ReadmeErr = writeFYReadme(filepath.Join(p, fyReadmeName), ReadmeText(f, now))
	res.ReadmeWritten = res.ReadmeErr == nil
	return res, nil
}

// writeFYReadme creates path exclusively (it never overwrites), writes text, syncs and closes.
func writeFYReadme(path, text string) (err error) {
	fh, err := openReadme(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := fh.Close(); err == nil && cerr != nil {
			err = cerr
		}
	}()
	if _, err = fh.WriteString(text); err != nil {
		return err
	}
	return fh.Sync()
}

// ReadmeText returns the README_FY.txt content for f (09 s6.9 step 5): ASCII, CRLF on every line,
// no BOM. The date is the IST calendar date of now as "D Mon YYYY" with an unpadded day (D-072).
func ReadmeText(f fy.FY, now time.Time) string {
	d := now.In(buildinfo.IST())
	date := fmt.Sprintf("%d %s %d", d.Day(), d.Month().String()[:3], d.Year())
	return fmt.Sprintf(
		"This folder is for the %s financial year (1 April %d to 31 March %d).\r\n"+
			"It was created automatically by AAM Backup on %s.\r\n"+
			"Everything saved in this folder is backed up every night.\r\n"+
			"You may keep or delete this note; the backup does not need it.\r\n",
		f.Name(), f.StartYear, f.Next().StartYear, date)
}

// ListDirs returns the names of root's direct subfolders, the facts fy.PlanPass decides a year's folders from.
// Files, links and junctions are left out (P16, P178: only folders can be year folders). A root that does not
// exist is ErrSourceMissing; one that cannot be listed is ErrSourceUnreadable, never "no folder".
func ListDirs(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %v", ErrSourceMissing, err)
		}
		return nil, fmt.Errorf("%w: %v", ErrSourceUnreadable, err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}
