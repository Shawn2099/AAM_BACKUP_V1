//go:build sim

// Command aamsim is the real-life simulation harness (docs/HARNESS.md). H1 and H3 have:
//
//	aamsim validate <scenario.toml>
//	aamsim seed  -scenario S -root DIR -journal FILE [-at TIME]
//	aamsim work  -scenario S -root DIR -journal FILE -from TIME -to TIME [-clock lapse|real]
//	aamsim judge -journal FILE -dest DIR [-versions DIR] -start TIME -end TIME [-skipped FILE]
//	             [-ledger FILE [-update-ledger]] [-retention-days N] [-mode whole|year] [-out FILE]
//	aamsim run [--dry [--standin] | --aam A] [--rclone R] [--resume] [--until-day N] [--lab-root ..] <scenario.toml>
//	aamsim cleanup [--purge] <lane | scenario.toml>
//	aamsim labfile <scenario.toml> [-out FILE]     (write and check the lab settings file only)
//	aamsim diskload -dir D -mb N -minutes M [-churn] (helper started by the server actor)
//	aamsim naswarm -secrets F -user U -local UNC -remote UNC -out F [-limit D] (helper started as SYSTEM by the NAS actor)
//
// Times are lab times, RFC 3339 or "2006-01-02T15:04" (Indian time).
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/sim/clock"
	"aam/internal/sim/journal"
	"aam/internal/sim/judge"
	"aam/internal/sim/labfile"
	"aam/internal/sim/office"
	"aam/internal/sim/scenario"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "validate":
		err = cmdValidate(os.Args[2:])
	case "seed":
		err = cmdSeed(os.Args[2:])
	case "work":
		err = cmdWork(os.Args[2:])
	case "judge":
		var pass bool
		pass, err = cmdJudge(os.Args[2:])
		if err == nil && !pass {
			os.Exit(1)
		}
	case "run":
		err = cmdRun(os.Args[2:])
	case "cleanup":
		err = cmdCleanup(os.Args[2:])
	case "diskload":
		err = cmdDiskload(os.Args[2:])
	case "naswarm":
		err = cmdNaswarm(os.Args[2:])
	case "oversee":
		err = cmdOversee(os.Args[2:])
	case "evidence":
		err = cmdEvidence(os.Args[2:])
	case "labfile":
		err = cmdLabfile(os.Args[2:])
	case "-h", "-help", "--help", "help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "aamsim:", err)
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `aamsim: the AAM Backup real-life harness (H1)
  aamsim validate <scenario.toml>
  aamsim seed  -scenario S -root DIR -journal FILE [-at TIME]
  aamsim work  -scenario S -root DIR -journal FILE -from TIME -to TIME [-clock lapse|real]
  aamsim judge -journal FILE -dest DIR [-versions DIR] -start TIME -end TIME [-skipped FILE]
               [-ledger FILE [-update-ledger]] [-retention-days N] [-mode whole|year] [-out FILE]
  aamsim run [--dry [--standin] | --aam A] [--rclone R] [--resume] [--until-day N] [--lab-root D --src-root D --dest-root D] <scenario.toml>
  aamsim cleanup [--purge] [--lab-root D ...] <lane | scenario.toml>
  aamsim labfile <scenario.toml> [-out FILE] [--lab-root D ...]
  aamsim oversee [--interval 1m] <scenario.toml>   (the detached overseer loop of a long lane)
  aamsim evidence [--to DIR] <scenario.toml>        (copy the lane's evidence to <lane folder>_evidence on the share)
Exit status of judge: 0 pass, 1 fail, 2 error.
`)
}

func parseTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.In(buildinfo.IST()), nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, buildinfo.IST()); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("time %q: use RFC 3339 or 2006-01-02T15:04 (Indian time)", s)
}

func cmdValidate(args []string) error {
	if len(args) != 1 {
		return errors.New("validate needs one scenario file")
	}
	s, err := scenario.Load(args[0])
	if err != nil {
		return err
	}
	d, _ := s.Profile()
	fmt.Printf("OK  lane %s: %d days from %s (%s), seed %d, mode %s\n", s.Lane.Name, s.Lane.Days, s.Lane.Start, s.Lane.Time, s.Lane.Seed, s.Program.Mode)
	total := 0
	for _, y := range d.Years {
		total += d.FilesByYear[y]
	}
	fmt.Printf("    data: size %s, %d files at the start over %v, file size %d..%d bytes\n", s.Data.Size, total, d.Years, d.MinFileSize, d.MaxFileSize)
	fmt.Printf("    staff: %d, %.1f actions per hour each; %d events, %d operator actions, %d expectations\n",
		s.Staff.Count, s.Staff.ActionsPerHour, len(s.Events), len(s.Operator.Actions), len(s.Expectations))
	for _, n := range s.NotImplemented() {
		fmt.Println("    NOT AVAILABLE YET:", n)
	}
	for _, n := range s.NeedsProduct() {
		fmt.Println("    NEEDS THE PRODUCT:", n)
	}
	return nil
}

// cmdLabfile writes the lane's lab settings file and checks its safety pairings, without installing or
// starting anything.
func cmdLabfile(args []string) error {
	fs := flag.NewFlagSet("labfile", flag.ExitOnError)
	out := fs.String("out", "", "write here instead of the lane's folder")
	labRoot := fs.String("lab-root", labfile.DefaultRoots.Lab, "harness root")
	srcRoot := fs.String("src-root", labfile.DefaultRoots.Src, "source root")
	destRoot := fs.String("dest-root", labfile.DefaultRoots.Dest, "destination root")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return errors.New("labfile needs one scenario file")
	}
	s, err := scenario.Load(fs.Arg(0))
	if err != nil {
		return err
	}
	p, err := lanePlan(s, labfile.Roots{Lab: *labRoot, Src: *srcRoot, Dest: *destRoot})
	if err != nil {
		return err
	}
	st := p.Settings()
	prog := labfile.Program{Wake: s.Program.Wake, Shutdown: s.Program.Shutdown, NASRemote: s.Lab.NAS == "remote"}
	if prog.NASRemote {
		st.NASLocalOK = false
	}
	if err := labfile.CheckSafety(st, prog); err != nil {
		return err
	}
	path := p.LabFile
	if *out != "" {
		path = *out
	}
	if err := st.Write(path); err != nil {
		return err
	}
	fmt.Printf("lab file %s written; safety pairings OK\n%s", path, st.Render())
	return nil
}

type common struct {
	scenario, root, journal string
}

func (c *common) flags(fs *flag.FlagSet) {
	fs.StringVar(&c.scenario, "scenario", "", "scenario TOML file")
	fs.StringVar(&c.root, "root", "", "source root (created by seed; must hold the harness marker)")
	fs.StringVar(&c.journal, "journal", "", "journal file (outside the root)")
}

func (c *common) check() error {
	if c.scenario == "" || c.root == "" || c.journal == "" {
		return errors.New("-scenario, -root and -journal are required")
	}
	if strings.HasPrefix(strings.ToLower(absOr(c.journal)), strings.ToLower(absOr(c.root))+`\`) {
		return errors.New("the journal must be outside the root")
	}
	return nil
}

func absOr(p string) string {
	if a, err := absPath(p); err == nil {
		return a
	}
	return p
}

func cmdSeed(args []string) error {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	var c common
	c.flags(fs)
	at := fs.String("at", "", "lab time of the seed (default: lane start 08:00)")
	_ = fs.Parse(args)
	if err := c.check(); err != nil {
		return err
	}
	s, err := scenario.Load(c.scenario)
	if err != nil {
		return err
	}
	t, _ := s.StartDate()
	t = t.Add(8 * time.Hour)
	if *at != "" {
		if t, err = parseTime(*at); err != nil {
			return err
		}
	}
	clk := clock.NewLapse(t)
	if _, err := os.Stat(c.journal); err == nil {
		return fmt.Errorf("journal %s already exists; a seed starts a new lane", c.journal)
	}
	root, err := office.CreateRoot(c.root, clk.Now())
	if err != nil {
		return err
	}
	jw, err := journal.Create(c.journal)
	if err != nil {
		return err
	}
	defer jw.Close()
	a, err := office.New(root, jw, clk, s, os.Stderr)
	if err != nil {
		return err
	}
	if err := a.Seed(); err != nil {
		return err
	}
	fmt.Printf("seeded %s: %d files (lab time %s)\n", root.Dir(), len(a.Files()), buildinfo.TS(clk.Now()))
	return a.Close()
}

func cmdWork(args []string) error {
	fs := flag.NewFlagSet("work", flag.ExitOnError)
	var c common
	c.flags(fs)
	fromS := fs.String("from", "", "lab start time (default: now for -clock real)")
	toS := fs.String("to", "", "lab end time")
	clk := fs.String("clock", "", "lapse (default for time-lapse lanes) or real")
	_ = fs.Parse(args)
	if err := c.check(); err != nil {
		return err
	}
	s, err := scenario.Load(c.scenario)
	if err != nil {
		return err
	}
	for _, n := range s.NotImplemented() {
		fmt.Fprintln(os.Stderr, "NOT IMPLEMENTED:", n)
	}
	mode := *clk
	if mode == "" {
		mode = s.Lane.Time
	}
	var from, to time.Time
	if *fromS == "" && mode == "real" {
		from = time.Now()
	} else if from, err = parseTime(*fromS); err != nil {
		return err
	}
	if to, err = parseTime(*toS); err != nil {
		return err
	}
	if !to.After(from) {
		return errors.New("-to must be after -from")
	}
	var ck clock.Clock
	switch mode {
	case "lapse":
		ck = clock.NewLapse(from)
	case "real":
		ck = clock.Real{}
	default:
		return fmt.Errorf("-clock %q: lapse or real", mode)
	}
	root, err := office.OpenRoot(c.root)
	if err != nil {
		return err
	}
	j, err := journal.Load(c.journal)
	if err != nil {
		return fmt.Errorf("journal: %w", err)
	}
	jw, err := journal.Create(c.journal)
	if err != nil {
		return err
	}
	defer jw.Close()
	a, err := office.New(root, jw, ck, s, os.Stderr)
	if err != nil {
		return err
	}
	if err := a.Resume(j, from); err != nil {
		return err
	}
	var stop atomic.Bool
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() { <-sig; stop.Store(true) }()
	a.SetStop(stop.Load)
	runErr := a.Run(from, to)
	closeErr := a.Close()
	fmt.Printf("work %s .. %s: %+v\n", buildinfo.TS(from), buildinfo.TS(to), a.Stats)
	return errors.Join(runErr, closeErr)
}

func cmdJudge(args []string) (bool, error) {
	fs := flag.NewFlagSet("judge", flag.ExitOnError)
	jp := fs.String("journal", "", "journal file")
	dest := fs.String("dest", "", "destination main root")
	vers := fs.String("versions", "", "destination _versions root (optional)")
	startS := fs.String("start", "", "run start (lab time)")
	endS := fs.String("end", "", "run end (lab time)")
	skippedF := fs.String("skipped", "", "file listing the paths the product reported as skipped, one per line")
	ledgerF := fs.String("ledger", "", "judge ledger file (history of what was seen in main)")
	update := fs.Bool("update-ledger", false, "write the new ledger back")
	ret := fs.Int("retention-days", 0, "retention of _versions in days (0: for ever)")
	mode := fs.String("mode", "whole", "whole or year")
	out := fs.String("out", "", "write the result as JSON here")
	_ = fs.Parse(args)
	if *jp == "" || *dest == "" || *startS == "" || *endS == "" {
		return false, errors.New("-journal, -dest, -start and -end are required")
	}
	start, err := parseTime(*startS)
	if err != nil {
		return false, err
	}
	end, err := parseTime(*endS)
	if err != nil {
		return false, err
	}
	j, err := journal.Load(*jp)
	if err != nil {
		return false, err
	}
	o := judge.Options{Journal: j, Dest: *dest, Versions: *vers, Start: start, End: end, Mode: *mode, RetentionDays: *ret}
	if *skippedF != "" {
		f, err := os.Open(*skippedF)
		if err != nil {
			return false, err
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if l := strings.TrimSpace(sc.Text()); l != "" {
				o.Skipped = append(o.Skipped, l)
			}
		}
		_ = f.Close()
	}
	if *ledgerF != "" {
		if o.Ledger, err = judge.LoadLedger(*ledgerF); err != nil {
			return false, err
		}
	}
	res, nl, err := judge.Judge(o)
	if err != nil {
		return false, err
	}
	fmt.Print(res.Summary())
	if *out != "" {
		if err := res.WriteJSON(*out); err != nil {
			return false, err
		}
	}
	if *update && *ledgerF != "" {
		if err := nl.Save(*ledgerF); err != nil {
			return false, err
		}
	}
	return res.Pass, nil
}

// lanePlan is the lane's plan; for lab.nas = "remote" its NAS is the scenario's folder on the real share
// (labfile.Plan.UseRemoteNAS), so the install, the judge and the cleanup all use that folder.
func lanePlan(s *scenario.Scenario, r labfile.Roots) (labfile.Plan, error) {
	p, err := labfile.NewPlan(s.Lane.Name, s.LabIndex(), r)
	if err != nil {
		return p, err
	}
	if s.Lab.NAS == "remote" {
		err = p.UseRemoteNAS(s.Lab.NASPath, s.Lab.NASUser)
	}
	return p, err
}
