//go:build sim && windows

package main

import (
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"aam/cmd/aamsim/internal/actors"
	"aam/cmd/aamsim/internal/win"
	"aam/internal/sim/labfile"
	"aam/internal/sim/ledger"
	"aam/internal/sim/scenario"
)

// cmdCleanup undoes everything the lane's actors made, from the ledger alone (works after a crash).
func cmdCleanup(args []string) error {
	fs := flag.NewFlagSet("cleanup", flag.ExitOnError)
	purge := fs.Bool("purge", false, "also delete the lane's folders (destinations, journal, results)")
	labRoot := fs.String("lab-root", labfile.DefaultRoots.Lab, "harness root")
	srcRoot := fs.String("src-root", labfile.DefaultRoots.Src, "source root")
	destRoot := fs.String("dest-root", labfile.DefaultRoots.Dest, "destination root")
	index := fs.Int("index", -1, "lab index when the lane name has no digits")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return errors.New("cleanup needs one lane name (L00_demo) or scenario file")
	}
	lane := fs.Arg(0)
	idx := *index
	if s, err := scenario.Load(lane); err == nil {
		lane, idx = s.Lane.Name, s.LabIndex()
	}
	p, err := labfile.NewPlan(lane, idx, labfile.Roots{Lab: *labRoot, Src: *srcRoot, Dest: *destRoot})
	if err != nil {
		return err
	}
	if _, err := os.Stat(actors.LedgerPath(p)); err != nil {
		return fmt.Errorf("no ledger at %s", actors.LedgerPath(p))
	}
	if st, _, _ := win.ServiceState(p.ServiceName); st == "running" {
		es, _ := ledger.Read(actors.LedgerPath(p))
		for _, x := range ledger.Outstanding(es) {
			if x.Kind == ledger.KindService {
				_ = win.StopLabService(p.ServiceName, p.ServiceName, time.Minute)
			}
		}
	}
	lines, err := actors.Cleanup(p, *purge, nil)
	for _, l := range lines {
		fmt.Println(l)
	}
	fmt.Printf("cleanup of %s: %d entries\n", p.Lane, len(lines))
	return err
}

// cmdDiskload is the disk-load helper the server actor starts: it writes and reads a file in a lab folder
// until the time is up (busy disk), or keeps overwriting it (churn: eats shadow storage on a lab volume).
func cmdDiskload(args []string) error {
	fs := flag.NewFlagSet("diskload", flag.ExitOnError)
	dir := fs.String("dir", "", "lab folder")
	mb := fs.Int("mb", 256, "file size")
	minutes := fs.Float64("minutes", 60, "how long")
	churn := fs.Bool("churn", false, "overwrite in place")
	_ = fs.Parse(args)
	if *dir == "" || filepath.Base(*dir) != "aamsim_diskload" {
		return errors.New("diskload: -dir must be an aamsim_diskload folder")
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	f := filepath.Join(*dir, "load.bin")
	buf := make([]byte, 1<<20)
	end := time.Now().Add(time.Duration(*minutes * float64(time.Minute)))
	for time.Now().Before(end) {
		h, err := os.OpenFile(f, os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			return err
		}
		for i := 0; i < *mb && time.Now().Before(end); i++ {
			_, _ = rand.Read(buf)
			if _, err := h.WriteAt(buf, int64(i)<<20); err != nil {
				h.Close()
				return err
			}
		}
		_ = h.Sync()
		if !*churn {
			_, _ = h.Seek(0, 0)
			for {
				if _, err := h.Read(buf); err != nil {
					break
				}
			}
		}
		h.Close()
	}
	return os.Remove(f)
}
