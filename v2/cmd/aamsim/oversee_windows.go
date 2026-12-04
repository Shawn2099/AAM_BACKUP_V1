//go:build sim && windows

package main

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"aam/cmd/aamsim/internal/win"
	"aam/internal/sim/labfile"
	"aam/internal/sim/oversee"
	"aam/internal/sim/scenario"
)

// cmdOversee is the detached overseer loop of a long lane (docs/HARNESS.md section 4a). It runs beside
// the launcher, looks every --interval, and writes results\overseer.log. It only judges and asks: a pause
// (hold.oversee) when the box's lab drive is low, a clean stop (stop.request) when the lane's data is over
// its budget or the NAS share's free space is near the product's floor. It never deletes anything.
func cmdOversee(args []string) error {
	fs := flag.NewFlagSet("oversee", flag.ExitOnError)
	interval := fs.Duration("interval", time.Minute, "how often to look")
	sizeEvery := fs.Duration("sizes", 30*time.Minute, "how often to measure the lane's folders")
	stall := fs.Duration("stall", 45*time.Minute, "no harness log change for this long (not held) is a stall")
	once := fs.Bool("once", false, "look once and exit")
	labRoot := fs.String("lab-root", labfile.DefaultRoots.Lab, "harness root")
	srcRoot := fs.String("src-root", labfile.DefaultRoots.Src, "source root")
	destRoot := fs.String("dest-root", labfile.DefaultRoots.Dest, "destination root")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return errors.New("oversee needs one scenario file")
	}
	sc, err := scenario.Load(fs.Arg(0))
	if err != nil {
		return err
	}
	p, err := lanePlan(sc, labfile.Roots{Lab: *labRoot, Src: *srcRoot, Dest: *destRoot})
	if err != nil {
		return err
	}
	logPath := filepath.Join(p.Results, "overseer.log")
	_ = os.MkdirAll(p.Results, 0o755)
	say := func(f string, a ...any) {
		appendLine(logPath, time.Now().Format("2006-01-02 15:04:05")+" [loop] "+fmt.Sprintf(f, a...))
	}
	if p.NASRemote {
		if pw := os.Getenv(labfile.RemoteNASPasswordEnv); pw != "" {
			w := win.WNetUser{User: p.NASUser, Password: pw}
			if err := w.Connect(p.NASShareRoot); err != nil {
				say("NAS share logon failed (sizes on the share unknown): %v", err)
			}
		}
	}
	self, _ := os.Executable()
	say("overseer pid %d starts for lane %s (interval %v, sizes every %v)", os.Getpid(), p.Lane, *interval, *sizeEvery)
	last, lastSay := "", time.Time{}
	var lastSizes time.Time
	var sz oversee.Sizes
	for {
		l := oversee.Liveness{Now: time.Now()}
		if fi, err := os.Stat(filepath.Join(p.Results, "aamsim.log")); err == nil {
			l.LogChanged = fi.ModTime()
		}
		if ps, err := win.ByImage(self); err == nil {
			for _, x := range ps {
				if int(x.PID) != os.Getpid() {
					l.HarnessAlive = true
				}
			}
		}
		if b, err := os.ReadFile(filepath.Join(p.Base, "launcher", "launcher.pid")); err == nil {
			var pid uint32
			if _, e := fmt.Sscan(strings.TrimSpace(string(b)), &pid); e == nil {
				if all, err := win.Processes(); err == nil {
					for _, x := range all {
						if x.PID == pid && strings.EqualFold(x.Name, "powershell.exe") {
							l.LauncherAlive = true
						}
					}
				}
			}
		}
		_, herr := os.Stat(holdStatePath(p))
		l.Held = herr == nil
		if rc, err := win.ByImage(filepath.Join(p.Bin, "rclone.exe")); err == nil {
			for _, x := range rc {
				if a := time.Since(x.Created); !x.Created.IsZero() && a > l.RcloneAge {
					l.RcloneAge = a
				}
			}
		}
		h := oversee.CheckLive(l, *stall)
		if time.Since(lastSizes) >= *sizeEvery || sz == (oversee.Sizes{}) {
			sz = oversee.Sizes{Source: dirBytes(p.Source), NAS: dirBytes(p.NASDir), Cloud: dirBytes(p.CloudRoot), NASFree: -1, BoxFree: -1}
			if p.NASRemote {
				sz.Evidence = dirBytes(p.NASDir + "_evidence")
			}
			lastSizes = time.Now()
		}
		if p.NASRemote {
			if free, _, err := win.FreeBytes(p.NASShareRoot + `\`); err == nil {
				sz.NASFree = int64(free)
			}
		}
		if free, _, err := win.FreeBytes(filepath.VolumeName(p.Base) + `\`); err == nil {
			sz.BoxFree = int64(free)
		}
		h = oversee.Merge(h, oversee.CheckSizes(sz, oversee.BudgetFor(p.NASRemote)))
		pausePath := filepath.Join(p.Base, "hold.oversee")
		switch {
		case len(h.Hard) > 0:
			if _, err := os.Stat(filepath.Join(p.Base, "stop.request")); err != nil {
				_ = os.WriteFile(filepath.Join(p.Base, "stop.request"), []byte(h.Line()+"\n"), 0o644)
				say("HARD: stop.request written: %s", h.Line())
			}
		case len(h.Pause) > 0:
			if _, err := os.Stat(pausePath); err != nil {
				_ = os.WriteFile(pausePath, []byte(h.Line()+"\n"), 0o644)
				say("PAUSE: hold.oversee written: %s", h.Line())
			}
		default:
			if _, err := os.Stat(pausePath); err == nil && oversee.PauseOver(sz, oversee.BudgetFor(p.NASRemote)) {
				_ = os.Remove(pausePath)
				say("pause cleared: NAS share free %d MB, box lab drive free %d MB", sz.NASFree>>20, sz.BoxFree>>20)
			}
		}
		line := h.Line()
		if line != last || time.Since(lastSay) > 30*time.Minute {
			say("%s | harness alive %v, launcher alive %v, held %v, log changed %s ago, rclone age %v | MB: source %d NAS %d cloud %d evidence %d NAS free %d box free %d",
				line, l.HarnessAlive, l.LauncherAlive, l.Held, time.Since(l.LogChanged).Round(time.Second), l.RcloneAge.Round(time.Second),
				sz.Source>>20, sz.NAS>>20, sz.Cloud>>20, sz.Evidence>>20, sz.NASFree>>20, sz.BoxFree>>20)
			last, lastSay = line, time.Now()
		}
		if *once {
			return nil
		}
		if _, err := os.Stat(filepath.Join(p.Base, "launcher", "DONE")); err == nil {
			say("the launcher marked the lane done: overseer exits")
			return nil
		}
		time.Sleep(*interval)
	}
}

// ---------- evidence ----------

// evidenceSources are the lane's files copied to the evidence folder: results, launcher logs, journal, state,
// the program's trace, logs and reports, and its settings. Never secrets (secrets, pki, keys, answers) and
// never data (source, NAS, bucket); the database stays on the box.
func evidenceSources(p labfile.Plan) map[string]string {
	return map[string]string{
		"results":             p.Results,
		"launcher":            filepath.Join(p.Base, "launcher"),
		"journal.jsonl":       filepath.Join(p.Base, "journal.jsonl"),
		"state.json":          filepath.Join(p.Base, "state.json"),
		"ledger.jsonl":        filepath.Join(p.Base, "ledger.jsonl"),
		"program/trace":       filepath.Join(p.Home, "trace"),
		"program/logs":        filepath.Join(p.Home, "logs"),
		"program/reports":     filepath.Join(p.Home, "reports"),
		"program/config.toml": filepath.Join(p.Home, "config.toml"),
	}
}

var evidenceSkip = []string{"secret", "pki", ".dpapi", "answers", "key.json", ".pem", ".key", ".db", ".db-wal", ".db-shm"}

func skipEvidence(rel string) bool {
	l := strings.ToLower(rel)
	for _, s := range evidenceSkip {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

// cmdEvidence copies the lane's evidence to <lane folder>_evidence on the share (or --to), incrementally:
// a file is copied again only when its size or time changed; files over 1 MB are stored gzipped. It
// never deletes anything, at the source or at the copy. A share that cannot be reached is an error for
// this call only: the launcher tries again later, and everything stays on the box.
func cmdEvidence(args []string) error {
	fs := flag.NewFlagSet("evidence", flag.ExitOnError)
	to := fs.String("to", "", "evidence folder (default: <lane folder on the share>_evidence)")
	labRoot := fs.String("lab-root", labfile.DefaultRoots.Lab, "harness root")
	srcRoot := fs.String("src-root", labfile.DefaultRoots.Src, "source root")
	destRoot := fs.String("dest-root", labfile.DefaultRoots.Dest, "destination root")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return errors.New("evidence needs one scenario file")
	}
	sc, err := scenario.Load(fs.Arg(0))
	if err != nil {
		return err
	}
	p, err := lanePlan(sc, labfile.Roots{Lab: *labRoot, Src: *srcRoot, Dest: *destRoot})
	if err != nil {
		return err
	}
	dst := *to
	if dst == "" {
		if !p.NASRemote {
			return errors.New("not a remote-NAS lane: give --to")
		}
		dst = p.NASDir + "_evidence"
	}
	if p.NASRemote && strings.HasPrefix(dst, `\\`) {
		pw := os.Getenv(labfile.RemoteNASPasswordEnv)
		if pw == "" {
			return fmt.Errorf("%s is not set", labfile.RemoteNASPasswordEnv)
		}
		w := win.WNetUser{User: p.NASUser, Password: pw}
		ours, err := logonEvidenceShare(w.Connect, p.NASShareRoot)
		if err != nil {
			return fmt.Errorf("share logon: %w", err)
		}
		if ours {
			defer func() { _ = w.Disconnect(p.NASShareRoot) }()
		}
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	n, bytes, err := copyEvidence(evidenceSources(p), dst)
	fmt.Printf("evidence: %d files copied (%d KB) to %s\n", n, bytes>>10, dst)
	return err
}

// logonEvidenceShare opens the share session for the evidence copy. Win32 1219 (multiple connections to a
// server under different credentials) and 85 (local name already in use) mean this logon session already holds a
// connection to that host: it is used and the copy is tried, as tools/trial/trial_lib.ps1 Connect-Share does. ours
// is false then, so the connection that was not made here is not dropped afterwards. The cause of the earlier
// 1219 failures stays not proven (docs/PILOT_PLAN.md F9). Any other error is returned.
func logonEvidenceShare(connect func(string) error, root string) (ours bool, err error) {
	err = connect(root)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, syscall.Errno(1219)), errors.Is(err, syscall.Errno(85)):
		return false, nil
	}
	return false, err
}

type manifestEntry struct {
	Size int64     `json:"size"`
	Mod  time.Time `json:"mod"`
}

// copyEvidence mirrors the sources (name in the copy -> path on the box) into dst, incrementally.
func copyEvidence(sources map[string]string, dst string) (int, int64, error) {
	manPath := filepath.Join(dst, "manifest.json")
	man := map[string]manifestEntry{}
	if b, err := os.ReadFile(manPath); err == nil {
		_ = json.Unmarshal(b, &man)
	}
	names := make([]string, 0, len(sources))
	for k := range sources {
		names = append(names, k)
	}
	sort.Strings(names)
	var copied int
	var total int64
	var errs []error
	for _, name := range names {
		root := sources[name]
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			key := filepath.ToSlash(filepath.Join(name, rel))
			if rel == "." {
				key = name
			}
			if skipEvidence(key) {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			if m, ok := man[key]; ok && m.Size == fi.Size() && m.Mod.Equal(fi.ModTime()) {
				return nil
			}
			out := filepath.Join(dst, filepath.FromSlash(key))
			gz := fi.Size() > 1<<20 && !strings.HasSuffix(strings.ToLower(key), ".gz")
			if gz {
				out += ".gz"
			}
			if cerr := copyOne(path, out, gz); cerr != nil {
				errs = append(errs, fmt.Errorf("%s: %w", key, cerr))
				return nil
			}
			man[key] = manifestEntry{Size: fi.Size(), Mod: fi.ModTime()}
			copied++
			total += fi.Size()
			return nil
		})
	}
	b, _ := json.MarshalIndent(man, "", " ")
	if err := os.WriteFile(manPath+".tmp", b, 0o644); err == nil {
		_ = os.Rename(manPath+".tmp", manPath)
	}
	return copied, total, errors.Join(errs...)
}

func copyOne(from, to string, gz bool) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	tmp := to + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	var w io.Writer = f
	var z *gzip.Writer
	if gz {
		z = gzip.NewWriter(f)
		w = z
	}
	_, cerr := io.Copy(w, in)
	if z != nil {
		if e := z.Close(); cerr == nil {
			cerr = e
		}
	}
	if e := f.Close(); cerr == nil {
		cerr = e
	}
	if cerr != nil {
		_ = os.Remove(tmp)
		return cerr
	}
	return os.Rename(tmp, to)
}
