//go:build sim

package office

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"aam/internal/sim/journal"
	"aam/internal/sim/scenario"
)

// Names ending in a dot or a space (P159, P184): Windows Explorer cannot make them, but other programs
// (a scanner, an unzip tool, a Mac on the share) can, through the \\?\ form of the path. The program cannot
// copy them; it skips them and mails the list once per year folder, with one resolved mail when they are
// fixed. The judge never expects them at a destination (judge.HasUncopiableName). Staff never pick them for
// ordinary work; "bad_name_fix" renames them to a proper name, as the person who reads the mail does.

// badName makes one file whose name ends with a dot ("dot") or a space ("space") in a client folder of the
// year (default: the current year).
func (a *Actor) badName(e scenario.Event, t time.Time) error {
	y := yearOr(a.yearParam(e), a.curYear(t))
	c := a.pickClient(y)
	if c == "" {
		return nil
	}
	end := "."
	if e.ParamString("kind", "dot") == "space" {
		end = " "
	}
	dir := c + "/Scans"
	pdir, err := a.abs(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		a.Stats.Errors++
		return nil
	}
	name := "Scanned letter" + end
	rel := dir + "/" + name
	data := a.newContent(rel, a.fileSize())
	seq, err := a.intent(journal.Rec{Op: journal.OpWrite, Path: rel, Kind: "badname", SHA256: journal.Hash(data), Size: int64(len(data))})
	if err != nil {
		return err
	}
	werr := os.WriteFile(longPrefix(filepath.Join(pdir, name)), data, 0o644)
	a.done(seq, werr)
	if werr == nil {
		a.badNames = append(a.badNames, rel)
	}
	return nil
}

// badNameFix renames every bad name made so far to a proper name in the same folder.
func (a *Actor) badNameFix(t time.Time) error {
	left := a.badNames[:0]
	for _, rel := range a.badNames {
		pdir, err := a.abs(path.Dir(rel))
		if err != nil {
			return err
		}
		to := a.freeName(path.Dir(rel), strings.TrimRight(path.Base(rel), " .")+".pdf")
		pto, err := a.abs(to)
		if err != nil {
			return err
		}
		seq, err := a.intent(journal.Rec{Op: journal.OpRename, Path: rel, To: to})
		if err != nil {
			return err
		}
		rerr := os.Rename(longPrefix(filepath.Join(pdir, path.Base(rel))), longPrefix(pto))
		a.done(seq, rerr)
		if rerr != nil {
			left = append(left, rel)
			continue
		}
		if fi, err := os.Stat(pto); err == nil {
			a.addFile(to, fi.Size())
		}
	}
	a.badNames = left
	return nil
}

// longPrefix gives the \\?\ form of an absolute path, so Windows keeps a trailing dot or space.
func longPrefix(p string) string {
	if strings.HasPrefix(p, `\\?\`) {
		return p
	}
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + p[2:]
	}
	return `\\?\` + p
}
