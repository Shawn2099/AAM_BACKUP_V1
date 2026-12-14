//go:build sim

package office

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"aam/internal/sim/scenario"
)

var (
	parseSize   = scenario.ParseSize
	sortStrings = sort.Strings
)

// officeEvent carries out one dated office event of the lane (mistakes, permissions, special writers).
func (a *Actor) officeEvent(e scenario.Event, first, last, day int, t time.Time) error {
	a.who = "event"
	defer func() { a.who = "office" }()
	a.note(fmt.Sprintf("event day %d: office %s %v", day, e.Event, e.Params))
	switch e.Event {
	case "mass_delete":
		return a.massDelete(e.ParamString("year", ""), e.ParamInt("files", 50), t)
	case "zip_and_delete":
		return a.zipAndDelete(e.ParamString("year", ""), e.ParamString("folder", ""), t)
	case "rename_client_folder":
		y := yearOr(e.ParamString("year", ""), a.curYear(t))
		c := ""
		if f := e.ParamString("folder", ""); f != "" {
			c = y + "/" + f
		} else {
			c = a.pickClient(y)
		}
		if c == "" || !a.hasClient(c) || a.busyBelow(c) {
			return nil
		}
		to := e.ParamString("to", path.Base(c)+" (old)")
		a.Stats.Mistakes++
		return a.rename(c, path.Dir(c)+"/"+to, true)
	case "move_client_folders":
		from := yearOr(e.ParamString("from", ""), a.prevYear(t))
		to := yearOr(e.ParamString("to", ""), a.curYear(t))
		if from == "" || from == to {
			return nil
		}
		for k := 0; k < e.ParamInt("count", 3); k++ {
			c := a.pickClient(from)
			if c == "" || a.busyBelow(c) || a.hasClient(to+"/"+path.Base(c)) {
				continue
			}
			if err := a.rename(c, to+"/"+path.Base(c), true); err != nil {
				return err
			}
		}
		a.Stats.Mistakes++
		return nil
	case "rename_year_folder":
		from, to := e.ParamString("from", ""), e.ParamString("to", "")
		// from is a year folder, or a folder at the root that was one (a year renamed away is put back).
		if from == "" || to == "" || !(a.isYear(from) || a.isRootDir(from)) {
			a.logf("rename_year_folder: %q not renamed (missing)", from)
			return nil
		}
		if a.busyBelow(from) {
			// A person whose rename is refused (a file is open) tries again a little later.
			n := e.ParamInt("_tries", 0)
			if n >= 16 {
				a.logf("rename_year_folder: %q not renamed (in use for 8 hours)", from)
				return nil
			}
			a.logf("rename_year_folder: %q in use, tried again in 30 min", from)
			e2 := e
			e2.Params = map[string]any{"_tries": int64(n + 1)}
			for k, v := range e.Params {
				if k != "_tries" {
					e2.Params[k] = v
				}
			}
			a.at(t.Add(30*time.Minute), "rename_year_folder again", func(tt time.Time) error { return a.officeEvent(e2, first, last, day, tt) })
			return nil
		}
		a.Stats.Mistakes++
		return a.rename(from, to, true)
	case "delete_folder":
		p := e.ParamString("path", "")
		if p == "" || a.busyBelow(p) {
			return nil
		}
		a.Stats.Mistakes++
		if err := a.remove(p, true); err != nil {
			return err
		}
		for i, y := range a.years {
			if y == p {
				a.years = append(a.years[:i], a.years[i+1:]...)
				break
			}
		}
		return nil
	case "create_year_folder":
		n := e.ParamString("name", scenario.FYName(scenario.FYStart(t)+1))
		if err := a.mkdir(n); err != nil {
			return err
		}
		if !a.isYear(n) {
			a.years = append(a.years, n)
		}
		return nil
	case "save_outside_year":
		folder := e.ParamString("folder", "")
		for k := 0; k < e.ParamInt("files", 3); k++ {
			dir := strings.Trim(folder, "/")
			name := docName(a.rng, a.fileKind())
			rel := name
			if dir != "" {
				rel = a.freeName(dir, name)
			} else if _, ok := a.fidx[rel]; ok {
				continue
			}
			if err := a.writeFile(rel, "create", a.newContent(rel, a.fileSize())); err != nil {
				return err
			}
			a.Stats.Added++
		}
		a.Stats.Mistakes++
		return nil
	case "deny_file", "deny_folder":
		dir := e.Event == "deny_folder"
		if day != first {
			return nil // one deny for the whole range of days; it ends after the last day
		}
		p := e.ParamString("path", "")
		if p == "" {
			if dir {
				p = a.pickClient(yearOr(a.yearParam(e), a.curYear(t)))
			} else {
				p = a.pickEventFile(e, t, func(f string) bool { return len(f) < 180 })
			}
		}
		if p == "" || a.busyBelow(p) {
			return nil
		}
		// With change, the file is first saved the ordinary way, so the next backup must read it (L00e: an
		// unchanged denied file is never read by a sync, so the deny showed nothing).
		if !dir && e.ParamBool("change", false) {
			if err := a.overwrite(p, "save"); err != nil {
				return err
			}
		}
		it, err := a.deny(p, dir)
		if err != nil || it == nil {
			return err
		}
		// Until the given hours, or the morning after the last day of the event.
		until := atMinutes(a.sc.DayDate(last+1), a.hoursStart-60)
		if h := e.ParamFloat("hours", 0); h > 0 {
			until = t.Add(time.Duration(h * float64(time.Hour)))
		}
		a.at(until, "allow "+p, func(time.Time) error { return a.allow(it) })
		return nil
	case "bad_name":
		return a.badName(e, t)
	case "bad_name_fix":
		return a.badNameFix(t)
	case "tally_overnight":
		a.forcedTally[dateKey(t)] = e.ParamString("lock", "")
		if a.tally != nil {
			a.tally.overnight = true // already open: the evening close is replaced below
		}
		return nil
	case "open_overnight":
		for k := 0; k < e.ParamInt("files", 2); k++ {
			f := a.pickOpenFile(func(f string) bool {
				x := strings.ToLower(path.Ext(f))
				return x == ".docx" || x == ".xlsx"
			})
			if f == "" {
				continue
			}
			if err := a.openDoc(f, t, true); err != nil {
				return err
			}
		}
		return nil
	case "mmap_write":
		return a.mmapWrite(e.ParamString("path", ""))
	case "same_size_rewrite":
		return a.sameSizeRewrite(e.ParamString("path", ""))
	case "late_night":
		until := hhmm(e.ParamString("until", ""), a.lateUntil)
		a.extraLate[dateKey(t)] = lateNight{until: until, staff: e.ParamInt("staff", a.sc.Staff.Count)}
		return nil
	case "copy_last_year":
		return a.copyLastYear(e.ParamString("folder", ""), t)
	case "save_file":
		// Staff save new documents into a client folder of a year (default the current one): a late file in the
		// old year in April, or one larger file ("size", for example "40MB"). A file that could not be written is
		// an event error (the day is then DAY INVALID).
		y := a.yearParam(e)
		if y == "" {
			if e.ParamString("year", "") != "" {
				return fmt.Errorf("save_file: no year folder %q", e.ParamString("year", ""))
			}
			y = a.curYear(t)
		}
		c := a.pickClient(y)
		if c == "" {
			return fmt.Errorf("save_file: no client folder in %q", y)
		}
		size := int64(-1)
		if s := e.ParamString("size", ""); s != "" {
			n, err := parseSize(s)
			if err != nil {
				return fmt.Errorf("save_file: %w", err)
			}
			size = n
		}
		for k := 0; k < e.ParamInt("files", 1); k++ {
			sz := size
			if sz < 0 {
				sz = a.fileSize()
			}
			rel := a.freeName(c, docName(a.rng, a.fileKind()))
			if err := a.writeFile(rel, "create", a.newContent(rel, sz)); err != nil {
				return err
			}
			if _, ok := a.fidx[rel]; !ok {
				return fmt.Errorf("save_file: %s was not written", rel)
			}
			a.Stats.Added++
		}
		return nil
	case "lock_file":
		// A program opens a file and holds it (exclusive or byte-range) for some hours; with change,
		// it first saves a new version the ordinary way (handle closed), as in exp A1.
		p := e.ParamString("path", "")
		if p == "" {
			p = a.pickEventFile(e, t, nil)
		}
		if p == "" || a.busyAt(p) {
			return nil
		}
		if e.ParamBool("change", false) {
			if err := a.overwrite(p, "save"); err != nil {
				return err
			}
		}
		kind := e.ParamString("lock", "exclusive")
		it, err := a.hold(p, kind)
		if err != nil || it == nil {
			return err
		}
		until := t.Add(time.Duration(e.ParamFloat("hours", 4) * float64(time.Hour)))
		a.at(until, "unlock "+p, func(time.Time) error { a.release(it); return nil })
		return nil
	}
	return fmt.Errorf("office event %q has no implementation", e.Event)
}

func yearOr(y, def string) string {
	if y != "" {
		return y
	}
	return def
}

// massDelete deletes whole client folders of a year until at least n files are gone (a slip in Explorer).
func (a *Actor) massDelete(year string, n int, t time.Time) error {
	y := yearOr(year, a.curYear(t))
	deleted := 0
	for tries := 0; deleted < n && tries < 200; tries++ {
		c := a.pickClient(y)
		if c == "" {
			break
		}
		if a.busyBelow(c) {
			continue
		}
		k := len(a.filesUnder(c))
		if err := a.remove(c, true); err != nil {
			return err
		}
		deleted += k
	}
	a.Stats.Mistakes++
	a.Stats.Deleted += deleted
	a.logf("mass delete in %s: %d files", y, deleted)
	return nil
}

// zipAndDelete zips a client folder next to itself and deletes the original folder.
func (a *Actor) zipAndDelete(year, folder string, t time.Time) error {
	y := yearOr(year, a.prevYear(t))
	if y == "" {
		y = a.curYear(t)
	}
	c := ""
	if folder != "" {
		c = y + "/" + folder
	} else {
		c = a.pickClient(y)
	}
	if c == "" || !a.hasClient(c) || a.busyBelow(c) {
		return nil
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) // fixed, so the zip bytes are repeatable
	for _, f := range a.filesUnder(c) {
		if isExcludedName(path.Base(f)) {
			continue
		}
		p, err := a.abs(f)
		if err != nil {
			return err
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			a.Stats.Errors++
			return nil
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f[len(c)+1:], Method: zip.Deflate, Modified: stamp})
		if err != nil {
			return err
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	zrel := a.freeName(path.Dir(c), path.Base(c)+".zip")
	if err := a.writeFile(zrel, "zip", buf.Bytes()); err != nil {
		return err
	}
	a.Stats.Mistakes++
	return a.remove(c, true)
}

// isRootDir reports a folder directly at the source root.
func (a *Actor) isRootDir(name string) bool {
	if strings.Contains(name, "/") {
		return false
	}
	p, err := a.abs(name)
	if err != nil {
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}
