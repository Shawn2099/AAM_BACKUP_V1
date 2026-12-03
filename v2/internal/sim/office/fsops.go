//go:build sim

package office

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"aam/internal/sim/journal"
)

// errSafety marks a refusal by the root guard. It stops the actor.
var errSafety = errors.New("safety")

// abs resolves a journal path inside the root; a refusal is fatal.
func (a *Actor) abs(rel string) (string, error) {
	p, err := a.root.Abs(rel)
	if err != nil {
		return "", fmt.Errorf("%w: %v", errSafety, err)
	}
	return p, nil
}

// intent records an action before it is made and makes the record durable, unless the actor is
// seeding (then records are batched and synced at the end of the seed).
func (a *Actor) intent(r journal.Rec) (int64, error) {
	r.T = a.clk.Now()
	if r.Actor == "" {
		r.Actor = a.who
	}
	if a.batch {
		return a.jw.Append(r)
	}
	return a.jw.AppendSync(r)
}

func (a *Actor) done(seq int64, err error) {
	r := journal.Rec{Op: journal.OpDone, Ref: seq, T: a.clk.Now(), Actor: a.who}
	if err != nil {
		r.Err = err.Error()
		a.Stats.Errors++
		a.logf("error: %v", err)
	}
	if _, jerr := a.jw.Append(r); jerr != nil {
		a.fatal = errors.Join(a.fatal, jerr)
	}
}

func (a *Actor) note(text string) {
	_, _ = a.jw.Append(journal.Rec{Op: journal.OpNote, T: a.clk.Now(), Note: text, Actor: a.who})
}

// writeFile writes data as the whole new content of rel (creating parents), journaled first.
func (a *Actor) writeFile(rel, kind string, data []byte) error {
	p, err := a.abs(rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		a.Stats.Errors++
		return nil
	}
	seq, err := a.intent(journal.Rec{Op: journal.OpWrite, Path: rel, Kind: kind, SHA256: journal.Hash(data), Size: int64(len(data))})
	if err != nil {
		return err
	}
	werr := os.WriteFile(p, data, 0o644)
	a.done(seq, werr)
	if werr == nil {
		a.addFile(rel, int64(len(data)))
	} else {
		a.removeFile(rel) // content unknown: the model leaves it alone from now on
	}
	return nil
}

// mkdir makes a folder (journaled for the record; the judge does not judge empty folders).
func (a *Actor) mkdir(rel string) error {
	p, err := a.abs(rel)
	if err != nil {
		return err
	}
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		return nil
	}
	seq, err := a.intent(journal.Rec{Op: journal.OpMkdir, Path: rel, Dir: true})
	if err != nil {
		return err
	}
	a.done(seq, os.MkdirAll(p, 0o755))
	return nil
}

// remove deletes a file, or a folder with everything in it.
func (a *Actor) remove(rel string, dir bool) error {
	p, err := a.abs(rel)
	if err != nil {
		return err
	}
	seq, err := a.intent(journal.Rec{Op: journal.OpDelete, Path: rel, Dir: dir})
	if err != nil {
		return err
	}
	var rerr error
	if dir {
		rerr = os.RemoveAll(p)
	} else {
		rerr = os.Remove(p)
	}
	a.done(seq, rerr)
	if rerr == nil {
		if dir {
			for _, f := range a.filesUnder(rel) {
				a.removeFile(f)
			}
			a.removeClientsUnder(rel)
		} else {
			a.removeFile(rel)
		}
	}
	return nil
}

// rename renames or moves a file or a folder. The target must not exist.
func (a *Actor) rename(from, to string, dir bool) error {
	pf, err := a.abs(from)
	if err != nil {
		return err
	}
	pt, err := a.abs(to)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(pt), 0o755); err != nil {
		a.Stats.Errors++
		return nil
	}
	seq, err := a.intent(journal.Rec{Op: journal.OpRename, Path: from, To: to, Dir: dir})
	if err != nil {
		return err
	}
	rerr := os.Rename(pf, pt)
	a.done(seq, rerr)
	if rerr != nil {
		return nil
	}
	if dir {
		for _, f := range a.filesUnder(from) {
			sz := a.sizes[f]
			a.removeFile(f)
			a.addFile(to+f[len(from):], sz)
		}
		a.renameClients(from, to)
	} else {
		sz := a.sizes[from]
		a.removeFile(from)
		a.addFile(to, sz)
	}
	return nil
}

// Model of the tree as the staff know it. Order of the slices is deterministic for a given history.

func (a *Actor) addFile(rel string, size int64) {
	if _, ok := a.fidx[rel]; !ok {
		a.fidx[rel] = len(a.files)
		a.files = append(a.files, rel)
	}
	a.sizes[rel] = size
}

func (a *Actor) removeFile(rel string) {
	i, ok := a.fidx[rel]
	if !ok {
		return
	}
	last := len(a.files) - 1
	a.files[i] = a.files[last]
	a.fidx[a.files[i]] = i
	a.files = a.files[:last]
	delete(a.fidx, rel)
	delete(a.sizes, rel)
}

func (a *Actor) filesUnder(dir string) []string {
	var out []string
	pre := dir + "/"
	for _, f := range a.files {
		if strings.HasPrefix(f, pre) {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

func (a *Actor) addClient(rel string) {
	for _, c := range a.clients {
		if c == rel {
			return
		}
	}
	a.clients = append(a.clients, rel)
}

func (a *Actor) removeClientsUnder(rel string) {
	out := a.clients[:0]
	for _, c := range a.clients {
		if c != rel && !strings.HasPrefix(c, rel+"/") {
			out = append(out, c)
		}
	}
	a.clients = out
}

func (a *Actor) renameClients(from, to string) {
	for i, c := range a.clients {
		if c == from || strings.HasPrefix(c, from+"/") {
			a.clients[i] = to + c[len(from):]
		}
	}
	for i, y := range a.years {
		if y == from {
			a.years[i] = to
		}
	}
}

// busyAt reports whether rel or a folder above it is in use (held, denied or open in a session).
func (a *Actor) busyAt(rel string) bool {
	if _, ok := a.busy[rel]; ok {
		return true
	}
	for d := path.Dir(rel); d != "." && d != "/"; d = path.Dir(d) {
		if _, ok := a.busy[d]; ok {
			return true
		}
	}
	return false
}

// busyBelow reports whether anything inside folder rel is in use.
func (a *Actor) busyBelow(rel string) bool {
	if a.busyAt(rel) {
		return true
	}
	pre := rel + "/"
	for b := range a.busy {
		if strings.HasPrefix(b, pre) {
			return true
		}
	}
	return false
}
