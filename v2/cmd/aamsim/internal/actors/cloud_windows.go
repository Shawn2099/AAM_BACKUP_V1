//go:build sim && windows

package actors

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"aam/cmd/aamsim/internal/win"
	"aam/internal/sim/fakekey"
	"aam/internal/sim/labfile"
	"aam/internal/sim/ledger"
	"aam/internal/sim/scenario"
)

// targetMarker is the product's destination marker file name (internal/core/target.MarkerName, copied:
// the harness does not import product packages that make decisions).
const targetMarker = ".AAM_TARGET_MOUNTED"

// everyone is the Everyone SID for icacls.
const everyone = "*S-1-1-0"

// Cloud is the bucket stand-in folder (HARNESS.md section 3, "Cloud").
type Cloud struct {
	e   *Env
	rng *rand.Rand
}

// NewCloud makes the folder and the stand-in key file.
func NewCloud(e *Env) (*Cloud, error) {
	p := e.Plan
	if err := os.MkdirAll(p.CloudRoot, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(p.Quarantine, 0o755); err != nil {
		return nil, err
	}
	// The stand-in's key: service-account shaped so `aam set-secret gcs_key_json --file` accepts it, but
	// clearly fake (internal/sim/fakekey). A missing file, or an older stand-in file in another shape, is
	// (re)written; a file that is not a fake key is never overwritten silently.
	if b, err := os.ReadFile(p.CloudKey); err != nil || fakekey.IsFake(b) != nil {
		if err == nil && !bytes.Contains(b, []byte("aamsim_lab_stand_in")) {
			return nil, fmt.Errorf("%s is not a harness fake key; remove it by hand", p.CloudKey)
		}
		if err := os.MkdirAll(filepath.Dir(p.CloudKey), 0o700); err != nil {
			return nil, err
		}
		if err := labfile.WriteAtomic(p.CloudKey, fakekey.New(p.Lane)); err != nil {
			return nil, err
		}
	}
	return &Cloud{e: e, rng: rand.New(rand.NewPCG(uint64(e.Sc.Lane.Seed), 77))}, nil
}

// Apply carries out a cloud event.
func (c *Cloud) Apply(ev scenario.Event, begin bool) error {
	p := c.e.Plan
	switch ev.Event {
	case "unreachable":
		return c.deny(begin, "(OI)(CI)F", "unreachable")
	case "read_only":
		return c.deny(begin, "(OI)(CI)(W,D,DC,AD)", "read-only")
	case "reachable":
		return c.deny(false, "", "reachable")
	case "key_removed":
		if !begin {
			return c.restore(p.CloudKey, "key restored")
		}
		return c.moveAway(p.CloudKey, "key removed")
	case "key_restored":
		return c.restore(p.CloudKey, "key restored")
	case "object_changed":
		return c.objects(ev, true)
	case "object_deleted":
		return c.objects(ev, false)
	case "marker_removed":
		return c.moveAway(filepath.Join(p.CloudRoot, targetMarker), "marker removed")
	case "marker_replaced":
		m := filepath.Join(p.CloudRoot, targetMarker)
		if err := c.moveAway(m, "marker saved before replacing"); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.WriteFile(m, []byte("{\"install\":\"aamsim-another-install\"}\n"), 0o644); err != nil {
			return err
		}
		c.e.Note("cloud", "marker replaced by another install's")
		return nil
	}
	return fmt.Errorf("cloud event %q not handled", ev.Event)
}

func (c *Cloud) deny(begin bool, rights, what string) error {
	p := c.e.Plan
	if !c.e.Admin {
		return ErrNeedsAdmin
	}
	if begin {
		if err := c.e.Make(ledger.KindACL, p.CloudRoot, map[string]string{"who": everyone}, func() error { return win.Deny(p.CloudRoot, everyone, rights) }); err != nil {
			return err
		}
		c.e.Note("cloud", "bucket stand-in "+what)
		return nil
	}
	if err := win.RemoveDeny(p.CloudRoot, everyone); err != nil {
		return err
	}
	c.e.Undone(ledger.KindACL, p.CloudRoot, "reachable")
	c.e.Note("cloud", "bucket stand-in reachable and writable again")
	return nil
}

func (c *Cloud) quarantinePath(orig string) string {
	return filepath.Join(c.e.Plan.Quarantine, fmt.Sprintf("%d_%s", time.Now().UnixNano(), filepath.Base(orig)))
}

func (c *Cloud) moveAway(orig, what string) error {
	to := c.quarantinePath(orig)
	err := c.e.Make(ledger.KindMove, orig, map[string]string{"to": to}, func() error { return os.Rename(orig, to) })
	if err == nil {
		c.e.Note("cloud", what+": "+orig)
	}
	return err
}

// restore moves back the newest quarantined copy of orig.
func (c *Cloud) restore(orig, what string) error {
	es, err := ledger.Read(c.e.Ledger.Path())
	if err != nil {
		return err
	}
	for _, x := range ledger.Outstanding(es) {
		if x.Kind == ledger.KindMove && strings.EqualFold(x.Name, orig) {
			if err := os.Rename(x.Params["to"], orig); err != nil {
				return err
			}
			_ = c.e.Ledger.Mark(x.Seq, ledger.Undone, what)
			c.e.Note("cloud", what+": "+orig)
			return nil
		}
	}
	return fmt.Errorf("%s: nothing moved away to restore", orig)
}

// objects changes (same size, same date) or deletes objects of the bucket stand-in. Every change is in
// the journal with the path and both hashes, so the judge knows the damage was the world's.
func (c *Cloud) objects(ev scenario.Event, change bool) error {
	p := c.e.Plan
	var files []string
	if rel := ev.ParamString("path", ""); rel != "" {
		files = []string{filepath.Join(p.CloudRoot, filepath.FromSlash(rel))}
	} else {
		root := p.CloudRoot
		if y := ev.ParamString("year", ""); y != "" {
			root = filepath.Join(p.CloudRoot, y) // damage inside one year folder (an open year is checked weekly)
		}
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && d.Name() != targetMarker {
				files = append(files, path)
			}
			return nil
		})
		sort.Strings(files)
		c.rng.Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
		if n := ev.ParamInt("count", 1); n < len(files) {
			files = files[:n]
		}
	}
	if len(files) == 0 {
		return fmt.Errorf("no objects in the bucket stand-in")
	}
	for _, f := range files {
		if !change {
			if err := c.moveAway(f, "object deleted"); err != nil {
				return err
			}
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		st, _ := os.Stat(f)
		old := sha(b)
		if len(b) == 0 {
			continue
		}
		mid := len(b) / 2
		for i := mid; i < mid+16 && i < len(b); i++ {
			b[i] ^= 0x5A
		}
		if err := os.WriteFile(f, b, 0o644); err != nil {
			return err
		}
		_ = os.Chtimes(f, st.ModTime(), st.ModTime())
		c.e.Note("cloud", fmt.Sprintf("object changed (same size, same date): %s sha256 %s -> %s", f, old[:12], sha(b)[:12]))
	}
	return nil
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
