//go:build sim && windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"aam/internal/sim/scenario"
)

// remoteNASDamage changes the bytes of count files of the current year in the lane's NAS main folder
// (same size, same modification time), through the harness's own logon: a disk or a person damaging the
// NAS copy. The nightly sync (size and time) does not see it; the weekly full check must find and recopy it
// (L18, SC-07). Only the lane's own folder is touched.
func (c *controller) remoteNASDamage(count int) error {
	p := c.plan
	if c.remoteNASUser != nil {
		_ = c.remoteNASUser.Connect(p.NASShareRoot)
	}
	year := scenario.FYStart(c.tl.Now())
	var files []string
	ents, err := os.ReadDir(p.NASMain)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if !e.IsDir() || scenario.YearStartOf(e.Name()) != year {
			continue
		}
		_ = filepath.WalkDir(filepath.Join(p.NASMain, e.Name()), func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && !strings.Contains(strings.ToLower(path), `\_versions\`) {
				files = append(files, path)
			}
			return nil
		})
	}
	if len(files) == 0 {
		return fmt.Errorf("no files of FY starting %d in the NAS main folder", year)
	}
	sort.Strings(files)
	rng := rand.New(rand.NewPCG(uint64(c.sc.Lane.Seed), uint64(c.tl.Now().Unix())))
	rng.Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
	if count < len(files) {
		files = files[:count]
	}
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil || st.Size() == 0 {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		old := sha256.Sum256(b)
		mid := len(b) / 2
		for i := mid; i < mid+16 && i < len(b); i++ {
			b[i] ^= 0x5A
		}
		if err := os.WriteFile(f, b, 0o644); err != nil {
			return err
		}
		_ = os.Chtimes(f, st.ModTime(), st.ModTime())
		now := sha256.Sum256(b)
		c.env.Note("nas", fmt.Sprintf("NAS copy damaged (same size, same date): %s sha256 %s -> %s", f, hex.EncodeToString(old[:6]), hex.EncodeToString(now[:6])))
	}
	return nil
}
