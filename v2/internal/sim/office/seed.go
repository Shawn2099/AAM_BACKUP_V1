//go:build sim

package office

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"aam/internal/sim/journal"
	"aam/internal/sim/scenario"
)

// Seed builds the starting tree of the lane in an empty harness root: year folders, client folders,
// documents to the size profile, the name styles asked for, the Tally data folder and the large
// daily-changing files. It is repeatable: the same seed and lane give the same tree, byte for byte.
func (a *Actor) Seed() error {
	if len(a.files) > 0 {
		return fmt.Errorf("seed: the model already has %d files", len(a.files))
	}
	r := rand.New(rand.NewPCG(uint64(a.seed), 0x5eed))
	now := a.clk.Now()
	a.batch = true
	defer func() { a.batch = false }()
	a.who = "seed"
	defer func() { a.who = "office" }()
	a.note(fmt.Sprintf("seed: lane %s, size %s, seed %d", a.sc.Lane.Name, a.sc.Data.Size, a.seed))

	pool := append([]string(nil), plainClients...)
	styles := map[string]bool{}
	for _, s := range a.sc.Data.NameStyles {
		styles[s] = true
	}
	if styles["special"] {
		pool = append(pool, specialClients...)
	}
	if styles["malayalam"] {
		pool = append(pool, malayalamClients...)
	}
	sizeOf := func() int64 {
		lo, hi := a.data.MinFileSize, a.data.MaxFileSize
		if hi <= lo {
			return lo
		}
		return lo + r.Int64N(hi-lo+1)
	}
	kindOf := func() string {
		mix := a.sc.Data.Mix
		if len(mix) == 0 {
			return pickWeighted(r, []string{"pdf", "xlsx", "docx", "jpg", "xml", "txt"}, []float64{35, 20, 20, 15, 5, 5})
		}
		ks := make([]string, len(mix))
		ws := make([]float64, len(mix))
		for i, m := range mix {
			ks[i], ws[i] = m.Kind, m.Weight
		}
		return pickWeighted(r, ks, ws)
	}
	write := func(rel, kind string, size int64) error {
		return a.writeFile(rel, kind, genBytes(a.seed, rel+"#seed", size))
	}

	cur := scenario.FYName(scenario.FYStart(now))
	for _, y := range a.data.Years {
		if err := a.mkdir(y); err != nil {
			return err
		}
		a.years = append(a.years, y)
		if err := write(y+"/desktop.ini", "seed", 120); err != nil {
			return err
		}
		// Clients of this year: a stable core of the firm's clients plus some that come and go.
		clients := append([]string(nil), pool...)
		r.Shuffle(len(clients), func(i, j int) { clients[i], clients[j] = clients[j], clients[i] })
		nc := min(a.data.Clients, len(clients))
		// Always include the special and Malayalam names when asked, so every year has them.
		chosen := map[string]bool{}
		var names []string
		for _, c := range clients {
			if (styles["special"] && contains(specialClients, c)) || (styles["malayalam"] && contains(malayalamClients, c)) {
				if len(names) < nc {
					names = append(names, c)
					chosen[c] = true
				}
			}
		}
		for _, c := range clients {
			if len(names) >= nc {
				break
			}
			if !chosen[c] {
				names = append(names, c)
			}
		}
		if len(names) == 0 {
			names = []string{"General"}
		}
		for _, c := range names {
			if err := a.mkdir(y + "/" + c); err != nil {
				return err
			}
			a.addClient(y + "/" + c)
		}
		n := a.data.FilesByYear[y]
		for k := 0; k < n; k++ {
			c := y + "/" + names[r.IntN(len(names))]
			kind := kindOf()
			dir := c + "/" + pick(r, subFolders)
			rel := a.freeName(dir, docName(r, kind))
			if err := write(rel, "seed", sizeOf()); err != nil {
				return err
			}
			if kind == "jpg" && r.IntN(3) == 0 {
				if _, ok := a.fidx[dir+"/Thumbs.db"]; !ok {
					if err := write(dir+"/Thumbs.db", "seed", 16*1024); err != nil {
						return err
					}
				}
			}
		}
	}
	if len(a.years) == 0 {
		return nil
	}
	newest := a.years[len(a.years)-1]
	if a.isYear(cur) {
		newest = cur
	}
	clientsOf := func(y string) []string {
		var out []string
		for _, c := range a.clients {
			if strings.HasPrefix(c, y+"/") {
				out = append(out, c)
			}
		}
		return out
	}
	cs := clientsOf(newest)
	if styles["long"] && len(cs) > 0 {
		dir := cs[0] + "/Correspondence/" + longParts[0] + "/" + longParts[1]
		rel := dir + "/" + longParts[2] + ".pdf"
		if err := write(rel, "seed", sizeOf()); err != nil {
			return err
		}
	}
	if styles["case"] && len(cs) > 1 {
		// Names that differ only in case, in two client folders.
		if err := write(cs[0]+"/GST/Notice.pdf", "seed", sizeOf()); err != nil {
			return err
		}
		if err := write(cs[1]+"/GST/NOTICE.pdf", "seed", sizeOf()); err != nil {
			return err
		}
	}
	if a.sc.Data.Tally {
		for _, n := range []string{"Company.900", "Master.900", "Tran.900", "LinkMgr.900"} {
			rel := newest + "/Tally/Data/10000/" + n
			if err := write(rel, "seed", sizeOf()); err != nil {
				return err
			}
			a.special[rel] = true
		}
	}
	for _, l := range a.sc.Data.LargeDaily {
		sz, err := scenario.ParseSize(l.Size)
		if err != nil {
			return err
		}
		rel := newest + "/" + strings.Trim(l.Name, "/")
		if err := write(rel, "seed", sz); err != nil {
			return err
		}
		a.special[rel] = true
	}
	a.batch = false
	a.note(fmt.Sprintf("seed done: %d files", len(a.files)))
	return a.jw.Sync()
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Resume rebuilds the staff model from the journal of earlier runs, as of time t, so a new `work` run
// continues the same office. Holders of the earlier process are gone with it.
func (a *Actor) Resume(j *journal.Journal, t time.Time) error {
	if len(a.files) > 0 {
		return fmt.Errorf("resume: the model already has files")
	}
	if open := j.Open(); len(open) > 0 {
		// The earlier process ended without releasing these; its handles died with it, and a deny ACL
		// may still be there. Remove denies; record handles as gone.
		for _, h := range open {
			r := journal.Rec{T: a.clk.Now(), Path: h.Path, Handle: h.Handle, Note: "released at resume (earlier process ended)"}
			if h.Kind == "deny_read" {
				p, err := a.abs(h.Path)
				if err != nil {
					return err
				}
				if err := allowRead(p); err != nil {
					return fmt.Errorf("resume: restoring access to %s: %w", h.Path, err)
				}
				r.Op, r.Dir = journal.OpAllow, h.Dir
			} else {
				r.Op = journal.OpUnlock
			}
			if _, err := a.jw.AppendSync(r); err != nil {
				return err
			}
		}
	}
	tree := j.TreeAt(t)
	paths := make([]string, 0, len(tree))
	for p := range tree {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	years := map[string]bool{}
	for _, y := range a.data.Years {
		years[y] = true
	}
	for _, p := range paths {
		st := tree[p]
		if !st.Stable() {
			continue
		}
		a.addFile(p, st.Versions[0].Size)
		if strings.Contains(p, "/Tally/Data/") {
			a.special[p] = true
		}
		for _, l := range a.sc.Data.LargeDaily {
			if strings.HasSuffix(p, "/"+strings.Trim(l.Name, "/")) {
				a.special[p] = true
			}
		}
		if top := topDir(p); top != "" && scenario.LooksLikeYear(top) {
			years[top] = true
		}
	}
	for y := range years {
		a.years = append(a.years, y)
	}
	sort.Strings(a.years)
	for _, p := range paths {
		parts := strings.Split(p, "/")
		if len(parts) >= 3 && years[parts[0]] && parts[1] != "Tally" {
			a.addClient(parts[0] + "/" + parts[1])
		}
	}
	// Leftover ~$ owner files of documents that were open stay as Office leaves them after a crash;
	// pickFile never chooses them.
	return nil
}
