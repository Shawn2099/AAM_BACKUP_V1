//go:build sim

package office

import (
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/sim/journal"
)

var defaultActionMix = map[string]float64{
	"add": 25, "edit": 35, "rename": 5, "move": 4, "delete": 6, "create_folder": 3, "copy_template": 1,
}

var actionOrder = []string{"add", "edit", "rename", "move", "delete", "create_folder", "copy_template", "same_size_rewrite", "mmap_write"}

func (a *Actor) actionKind() string {
	w := map[string]float64{}
	if len(a.sc.Staff.Mix) == 0 {
		for k, v := range defaultActionMix {
			w[k] = v
		}
	}
	for _, m := range a.sc.Staff.Mix {
		w[m.Kind] += m.Weight
	}
	ws := make([]float64, len(actionOrder))
	for i, k := range actionOrder {
		ws[i] = w[k]
	}
	return pickWeighted(a.rng, actionOrder, ws)
}

// workYear picks the year folder for ordinary work: mostly the current one; January to March the next
// one is in use too (CONTEXT.md). The old year is not used after 1 April (P111).
func (a *Actor) workYear(t time.Time) string {
	cur := a.curYear(t)
	if next := a.nextYear(t); next != "" && a.rng.IntN(5) == 0 {
		return next
	}
	return cur
}

func (a *Actor) doAction(i int, t time.Time) error {
	switch a.actionKind() {
	case "add":
		return a.addDoc(t)
	case "edit":
		f := a.pickFile(a.inWorkYears(t))
		if f == "" {
			return nil
		}
		ext := strings.ToLower(path.Ext(f))
		if ext == ".docx" || ext == ".xlsx" {
			return a.openDoc(f, t, false)
		}
		return a.overwrite(f, "save")
	case "rename":
		f := a.pickFile(a.inWorkYears(t))
		if f == "" {
			return nil
		}
		to := a.freeName(path.Dir(f), docName(a.rng, strings.TrimPrefix(path.Ext(f), ".")))
		a.Stats.Renamed++
		return a.rename(f, to, false)
	case "move":
		f := a.pickFile(a.inWorkYears(t))
		if f == "" {
			return nil
		}
		c := a.pickClient(topDir(f))
		if c == "" {
			return nil
		}
		to := a.freeName(c+"/"+pick(a.rng, subFolders), path.Base(f))
		if to == f {
			return nil
		}
		a.Stats.Moved++
		return a.rename(f, to, false)
	case "delete":
		f := a.pickFile(a.inWorkYears(t))
		if f == "" {
			return nil
		}
		a.Stats.Deleted++
		return a.remove(f, false)
	case "create_folder":
		return a.createClient(t)
	case "copy_template":
		return a.copyLastYear("", t)
	case "same_size_rewrite":
		return a.sameSizeRewrite("")
	case "mmap_write":
		return a.mmapWrite("")
	}
	return nil
}

func (a *Actor) addDoc(t time.Time) error {
	c := a.pickClient(a.workYear(t))
	if c == "" {
		return a.createClient(t)
	}
	kind := a.fileKind()
	dir := c + "/" + pick(a.rng, subFolders)
	rel := a.freeName(dir, docName(a.rng, kind))
	if err := a.writeFile(rel, "create", a.newContent(rel, a.fileSize())); err != nil {
		return err
	}
	a.Stats.Added++
	if kind == "jpg" {
		// Explorer's thumbnail cache next to pictures.
		th := dir + "/Thumbs.db"
		if !a.busyAt(th) {
			if err := a.writeFile(th, "thumbs", a.newContent(th, int64(8*1024+a.rng.IntN(56*1024)))); err != nil {
				return err
			}
		}
	}
	return nil
}

// overwrite saves a whole new content in place (programs that are not Office), size within 20% of the old.
func (a *Actor) overwrite(rel, kind string) error {
	size := a.sizes[rel]
	size = size + size*int64(a.rng.IntN(41)-20)/100
	size = min(max(size, a.data.MinFileSize), max(a.data.MaxFileSize, a.data.MinFileSize))
	if size <= 0 {
		size = 1024
	}
	a.Stats.Changed++
	return a.writeFile(rel, kind, a.newContent(rel, size))
}

// createClient makes a new client folder in the current year with a few documents.
func (a *Actor) createClient(t time.Time) error {
	y := a.curYear(t)
	var name string
	for try := 0; try < 20; try++ {
		name = a.clientName()
		if !a.hasClient(y + "/" + name) {
			break
		}
		name = fmt.Sprintf("%s %d", name, 2+a.rng.IntN(98))
	}
	c := y + "/" + name
	if a.hasClient(c) {
		return nil
	}
	if err := a.mkdir(c); err != nil {
		return err
	}
	a.addClient(c)
	a.Stats.Folders++
	for k := 0; k < 1+a.rng.IntN(3); k++ {
		kind := a.fileKind()
		rel := a.freeName(c+"/"+pick(a.rng, subFolders), docName(a.rng, kind))
		if err := a.writeFile(rel, "create", a.newContent(rel, a.fileSize())); err != nil {
			return err
		}
		a.Stats.Added++
	}
	return nil
}

func (a *Actor) hasClient(c string) bool {
	for _, x := range a.clients {
		if strings.EqualFold(x, c) {
			return true
		}
	}
	return false
}

func (a *Actor) clientName() string {
	pool := plainClients
	for _, s := range a.sc.Data.NameStyles {
		switch s {
		case "malayalam":
			pool = append(append([]string(nil), pool...), malayalamClients...)
		case "special":
			pool = append(append([]string(nil), pool...), specialClients...)
		}
	}
	return pick(a.rng, pool)
}

// copyLastYear copies a client folder of the previous year into the current year as a template.
func (a *Actor) copyLastYear(folder string, t time.Time) error {
	prev, cur := a.prevYear(t), a.curYear(t)
	if prev == "" || prev == cur {
		return nil
	}
	src := ""
	if folder != "" {
		src = prev + "/" + folder
	} else {
		for try := 0; try < 10; try++ {
			c := a.pickClient(prev)
			if c != "" && !a.hasClient(cur+"/"+path.Base(c)) {
				src = c
				break
			}
		}
	}
	if src == "" || a.busyBelow(src) {
		return nil
	}
	dst := cur + "/" + path.Base(src)
	if a.hasClient(dst) {
		return nil
	}
	a.addClient(dst)
	a.Stats.Folders++
	for _, f := range a.filesUnder(src) {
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
			continue
		}
		if err := a.writeFile(dst+f[len(src):], "copy", b); err != nil {
			return err
		}
		a.Stats.Added++
	}
	return nil
}

// ---------- Office documents ----------

// openDoc opens a document as Word or Excel would: the ~$ owner file appears, Excel keeps the workbook
// open with read sharing, saves follow, and the document is closed later (or left open overnight).
func (a *Actor) openDoc(doc string, t time.Time, forceOvernight bool) error {
	if a.busyAt(doc) {
		return nil
	}
	lock := path.Dir(doc) + "/" + lockFileName(path.Base(doc))
	if err := a.writeFile(lock, "lockfile", genBytes(a.seed, lock+"#owner", 162)); err != nil {
		return err
	}
	s := &session{doc: doc, lock: lock}
	a.sessions[doc] = s
	a.busy[doc] = "open"
	a.busy[lock] = "open"
	a.Stats.OpenedDocs++
	if strings.EqualFold(path.Ext(doc), ".xlsx") {
		h, err := a.hold(doc, journal.LockShareRead)
		if err != nil {
			return err
		}
		s.h = h
	}
	s.overnight = forceOvernight || a.rng.Float64() < a.sc.Staff.OpenOvernightShare
	tSave := t
	for k := 0; k < 1+a.rng.IntN(2); k++ {
		tSave = tSave.Add(time.Duration(3+a.rng.IntN(40)) * time.Minute)
		a.at(tSave, "save "+doc, func(time.Time) error { return a.saveDoc(doc) })
	}
	closeAt := tSave.Add(time.Duration(1+a.rng.IntN(20)) * time.Minute)
	if s.overnight {
		closeAt = a.nextWorkMorning(t).Add(time.Duration(a.rng.IntN(45)) * time.Minute)
		a.Stats.LeftOpen++
	}
	a.at(closeAt, "close "+doc, func(time.Time) error { return a.closeDoc(doc) })
	return nil
}

// saveDoc saves as Word does: write the new content to a temporary file, rename the original to
// ~WRL####.tmp, rename the temporary file to the original name, delete the ~WRL file.
func (a *Actor) saveDoc(doc string) error {
	s := a.sessions[doc]
	if s == nil {
		return nil
	}
	if s.h != nil {
		a.release(s.h) // Excel lets go of its handle while it replaces the file
		s.h = nil
	}
	dir := path.Dir(doc)
	n := a.rng.IntN(10000)
	tmp := fmt.Sprintf("%s/~WRD%04d.tmp", dir, n)
	wrl := fmt.Sprintf("%s/~WRL%04d.tmp", dir, n)
	size := a.sizes[doc]
	size = size + size*int64(a.rng.IntN(21)-10)/100
	size = min(max(size, a.data.MinFileSize), max(a.data.MaxFileSize, a.data.MinFileSize))
	if err := a.writeFile(tmp, "temp", a.newContent(doc, size)); err != nil {
		return err
	}
	if err := a.rename(doc, wrl, false); err != nil {
		return err
	}
	if err := a.rename(tmp, doc, false); err != nil {
		return err
	}
	if err := a.remove(wrl, false); err != nil {
		return err
	}
	a.Stats.Changed++
	a.busy[doc] = "open"
	if strings.EqualFold(path.Ext(doc), ".xlsx") {
		h, err := a.hold(doc, journal.LockShareRead)
		if err != nil {
			return err
		}
		s.h = h
	}
	return nil
}

func (a *Actor) closeDoc(doc string) error {
	s := a.sessions[doc]
	if s == nil {
		return nil
	}
	a.release(s.h)
	delete(a.sessions, doc)
	delete(a.busy, doc)
	delete(a.busy, s.lock)
	if _, ok := a.fidx[s.lock]; ok {
		return a.remove(s.lock, false)
	}
	return nil
}

// ---------- Tally-style program ----------

func (a *Actor) tallyFiles() []string {
	var out []string
	for _, f := range a.files {
		if a.special[f] && strings.Contains(f, "/Tally/Data/") {
			out = append(out, f)
		}
	}
	sortStrings(out)
	return out
}

// tallyFilesAt are the Tally data files staff can work in at t: only the years the program still backs up
// (a retired year is never backed up again, P13, P253, so an edit there would show as a lost file and a
// wrong main copy). That is the lane's open years that staff work in at t (the current year, and from
// January the next), plus the previous year on 1 April itself: the night of 1 April makes its final backup.
// After that staff save new work in the new year's folder (P253), so Tally moves there (see tallyOpen).
func (a *Actor) tallyFilesAt(t time.Time) []string {
	in := a.inWorkYears(t)
	prev := a.prevYear(t)
	ist := t.In(buildinfo.IST())
	lastDay := ist.Month() == time.April && ist.Day() == 1
	var out []string
	for _, f := range a.tallyFiles() {
		top := topDir(f)
		if a.sc.OpenYear(top) && (in(f) || (lastDay && top == prev)) {
			out = append(out, f)
		}
	}
	return out
}

// finalBackupTonight says the files are in the previous year on 1 April: tonight's run is that year's final
// backup (see tallyFilesAt).
func (a *Actor) finalBackupTonight(t time.Time, files []string) bool {
	ist := t.In(buildinfo.IST())
	if ist.Month() != time.April || ist.Day() != 1 {
		return false
	}
	prev := a.prevYear(t)
	for _, f := range files {
		if prev != "" && topDir(f) == prev {
			return true
		}
	}
	return false
}

// seedTallyNewYear puts the Tally company folder in the current year's folder when it has none and none of
// the Tally files left is usable: the way a firm starts its new year's Tally data after 1 April. It writes
// the four data files through the journal like any other new file.
func (a *Actor) seedTallyNewYear(t time.Time) error {
	cur := a.curYear(t)
	if !a.isYear(cur) || !a.sc.OpenYear(cur) {
		return nil
	}
	for _, f := range a.tallyFiles() {
		if topDir(f) == cur {
			return nil
		}
	}
	for _, n := range []string{"Company.900", "Master.900", "Tran.900", "LinkMgr.900"} {
		rel := cur + "/Tally/Data/10000/" + n
		if err := a.writeFile(rel, "create", a.newContent(rel, a.fileSize())); err != nil {
			return err
		}
		a.special[rel] = true
	}
	return nil
}

// tallyOpen opens the company data files the way Tally does: held for the whole session (exclusive
// handles, or byte-range locks), written in place during the day, closed in the evening or left open.
func (a *Actor) tallyOpen(t time.Time) error {
	if a.tally != nil {
		return nil
	}
	kind := a.sc.Staff.TallyLock
	if forced, ok := a.forcedTally[dateKey(t)]; ok && forced != "" {
		kind = forced
	}
	if kind == "" {
		kind = journal.LockExclusive
	}
	ts := &tallyState{}
	files := a.tallyFilesAt(t)
	if len(files) == 0 {
		if err := a.seedTallyNewYear(t); err != nil {
			return err
		}
		files = a.tallyFilesAt(t)
	}
	for _, f := range files {
		if a.busyAt(f) {
			continue
		}
		h, err := a.hold(f, kind)
		if err != nil {
			return err
		}
		if h != nil {
			ts.items = append(ts.items, h)
		}
	}
	if len(ts.items) == 0 {
		return nil
	}
	a.tally = ts
	_, forced := a.forcedTally[dateKey(t)]
	ts.overnight = forced || a.rng.Float64() < a.sc.Staff.TallyOvernightShare
	if a.finalBackupTonight(t, files) {
		// The session's year is backed up for the last time tonight (1 April, P13, P253). Files held across that
		// run would be skipped, the final backup would end SKIPPED_FILES and the year would not retire. Staff
		// close Tally that evening, whatever the scenario's overnight share or tally_overnight event says.
		ts.overnight = false
	}
	end := atMinutes(t, a.hoursEnd)
	for k := 0; k < 3+a.rng.IntN(6); k++ {
		span := end.Sub(t)
		if span <= 0 {
			break
		}
		wt := t.Add(time.Duration(a.rng.Int64N(int64(span))))
		a.at(wt, "tally write", a.tallyWrite)
	}
	evening := end.Add(time.Duration(a.rng.IntN(30)) * time.Minute)
	a.at(evening, "tally evening", func(t time.Time) error {
		if a.tally != ts {
			return nil
		}
		if !ts.overnight {
			a.tallyClose(t)
			return nil
		}
		// Left open at midnight: closed the next working morning.
		a.Stats.TallyNights++
		a.at(a.nextWorkMorning(t).Add(15*time.Minute), "tally close", func(t time.Time) error {
			if a.tally == ts {
				a.tallyClose(t)
			}
			return nil
		})
		return nil
	})
	return nil
}

// tallyWrite changes a 4 KB block of one held file in place and sometimes appends, through the held handle.
func (a *Actor) tallyWrite(time.Time) error {
	if a.tally == nil || len(a.tally.items) == 0 {
		return nil
	}
	it := a.tally.items[a.rng.IntN(len(a.tally.items))]
	if _, ok := a.held[it.id]; !ok {
		return nil
	}
	cur, err := it.h.readAll()
	if err != nil {
		a.Stats.Errors++
		a.logf("tally read: %v", err)
		return nil
	}
	block := genBytes(a.seed, fmt.Sprintf("%s#tally#%d", it.rel, a.rng.Uint64()), 4096)
	off := int64(0)
	if len(cur) > 4096 {
		off = a.rng.Int64N(int64(len(cur)-4096)) &^ 4095
	}
	next := append([]byte(nil), cur...)
	if int(off)+len(block) > len(next) {
		next = append(next[:off], block...)
	} else {
		copy(next[off:], block)
	}
	var tail []byte
	tailAt := int64(len(next)) // the end after the block (a block past a short file grows it first)
	if a.rng.IntN(2) == 0 {
		tail = genBytes(a.seed, fmt.Sprintf("%s#tail#%d", it.rel, a.rng.Uint64()), int64(4096*(1+a.rng.IntN(16))))
		next = append(next, tail...)
	}
	seq, err := a.intent(journal.Rec{Op: journal.OpWrite, Path: it.rel, Kind: "inplace", SHA256: journal.Hash(next), Size: int64(len(next))})
	if err != nil {
		return err
	}
	werr := it.h.writeAt(block, off)
	if werr == nil && len(tail) > 0 {
		werr = it.h.writeAt(tail, tailAt)
	}
	a.done(seq, werr)
	if werr == nil {
		a.sizes[it.rel] = int64(len(next))
		a.Stats.Changed++
	}
	return nil
}

func (a *Actor) tallyClose(time.Time) {
	if a.tally == nil {
		return
	}
	for _, it := range a.tally.items {
		a.release(it)
	}
	a.tally = nil
}

// ---------- large daily-changing file (mail store) ----------

func (a *Actor) largeDaily(i int, t time.Time) error {
	l := a.sc.Data.LargeDaily[i]
	rel := a.curYear(t) + "/" + l.Name
	if _, ok := a.fidx[rel]; !ok || a.busyAt(rel) {
		return nil
	}
	p, err := a.abs(rel)
	if err != nil {
		return err
	}
	cur, rerr := os.ReadFile(p)
	if rerr != nil {
		a.Stats.Errors++
		return nil
	}
	change := int64(len(cur) / 50)
	if l.ChangePerDay != "" {
		change, _ = parseSize(l.ChangePerDay)
	}
	var appendN int64
	if l.AppendPerDay != "" {
		appendN, _ = parseSize(l.AppendPerDay)
	}
	next := append([]byte(nil), cur...)
	type patch struct {
		off int64
		b   []byte
	}
	var patches []patch
	for done := int64(0); done < change && len(cur) > 4096; done += 4096 {
		off := a.rng.Int64N(int64(len(cur)-4096)) &^ 4095
		b := genBytes(a.seed, fmt.Sprintf("%s#blk#%d", rel, a.rng.Uint64()), 4096)
		copy(next[off:], b)
		patches = append(patches, patch{off, b})
	}
	if appendN > 0 {
		b := genBytes(a.seed, fmt.Sprintf("%s#app#%d", rel, a.rng.Uint64()), appendN)
		patches = append(patches, patch{int64(len(cur)), b})
		next = append(next, b...)
	}
	seq, err := a.intent(journal.Rec{Op: journal.OpWrite, Path: rel, Kind: "inplace", SHA256: journal.Hash(next), Size: int64(len(next))})
	if err != nil {
		return err
	}
	f, werr := os.OpenFile(p, os.O_RDWR, 0)
	if werr == nil {
		for _, pt := range patches {
			if _, werr = f.WriteAt(pt.b, pt.off); werr != nil {
				break
			}
		}
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
	}
	a.done(seq, werr)
	if werr == nil {
		a.sizes[rel] = int64(len(next))
		a.Stats.Changed++
		if l.LeaveOpenOver {
			h, err := a.hold(rel, journal.LockShareRead)
			if err != nil {
				return err
			}
			if h != nil {
				a.at(a.nextWorkMorning(t).Add(5*time.Minute), "mail store close", func(time.Time) error { a.release(h); return nil })
			}
		}
	}
	return nil
}

// ---------- special writers ----------

// sameSizeRewrite writes a file twice within two seconds, both times with the same size.
func (a *Actor) sameSizeRewrite(rel string) error {
	if rel == "" {
		rel = a.pickOpenFile(nil)
	}
	if rel == "" || a.busyAt(rel) {
		return nil
	}
	size := a.sizes[rel]
	if size == 0 {
		return nil
	}
	if err := a.writeFile(rel, "rewrite", a.newContent(rel, size)); err != nil {
		return err
	}
	a.clk.SleepUntil(a.clk.Now().Add(time.Second))
	if err := a.writeFile(rel, "rewrite", a.newContent(rel, size)); err != nil {
		return err
	}
	a.Stats.Special++
	a.Stats.Changed++
	return nil
}

// mmapWrite changes 64 bytes of a file through a mapped view. Size and modification time stay as they
// were (exp A9); if Windows does change the time, it is recorded in the journal, not hidden.
func (a *Actor) mmapWrite(rel string) error {
	if rel == "" {
		rel = a.pickOpenFile(func(f string) bool { return a.sizes[f] >= 4096 })
	}
	if rel == "" || a.busyAt(rel) {
		return nil
	}
	p, err := a.abs(rel)
	if err != nil {
		return err
	}
	sz0, mt0, err := statSizeMtime(p)
	if err != nil || sz0 < 128 {
		return nil
	}
	off := a.rng.Int64N(sz0-64) &^ 63
	patch := genBytes(a.seed, fmt.Sprintf("%s#mmap#%d", rel, a.rng.Uint64()), 64)
	a.hid++
	id := fmt.Sprintf("h%d", a.hid)
	if _, err := a.jw.AppendSync(journal.Rec{Op: journal.OpLock, T: a.clk.Now(), Path: rel, Kind: journal.LockMmap, Handle: id, Actor: a.who}); err != nil {
		return err
	}
	var seq int64
	merr := mmapPatch(p, off, patch, func(next []byte) error {
		var err error
		seq, err = a.intent(journal.Rec{Op: journal.OpWrite, Path: rel, Kind: "mmap", SHA256: journal.Hash(next), Size: int64(len(next))})
		return err
	})
	if seq != 0 {
		a.done(seq, merr)
	}
	_, _ = a.jw.AppendSync(journal.Rec{Op: journal.OpUnlock, T: a.clk.Now(), Path: rel, Handle: id, Actor: a.who})
	if merr != nil {
		if seq == 0 {
			a.Stats.Errors++
			a.logf("mmap: %v", merr)
		}
		return nil
	}
	sz1, mt1, err := statSizeMtime(p)
	if err == nil && (sz1 != sz0 || mt1 != mt0) {
		a.note(fmt.Sprintf("mmap write to %s changed size %d->%d or mtime %d->%d", rel, sz0, sz1, mt0, mt1))
	}
	a.Stats.Special++
	a.Stats.Changed++
	return nil
}
