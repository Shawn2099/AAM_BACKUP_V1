//go:build sim && windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aam/cmd/aamsim/internal/actors"
	"aam/cmd/aamsim/internal/win"
	"aam/internal/buildinfo"
	"aam/internal/sim/journal"
	"aam/internal/sim/labca"
	"aam/internal/sim/labdb"
	"aam/internal/sim/labfile"
	"aam/internal/sim/ledger"
	"aam/internal/sim/mailsink"
	"aam/internal/sim/office"
	"aam/internal/sim/scenario"
	"aam/internal/sim/timelapse"
	"aam/internal/sim/timeline"
	"aam/internal/sim/trace"
)

// laneState is saved after every complete lab day (its morning judgment), for --resume.
type laneState struct {
	Lane       string        `json:"lane"`
	Scenario   string        `json:"scenario"`
	Seeded     bool          `json:"seeded"`
	LastDay    int           `json:"last_day"`    // last lab day whose night was judged
	ResumeAt   time.Time     `json:"resume_at"`   // lab time to continue from
	TrueOffset time.Duration `json:"true_offset"` // at the save
	Skew       time.Duration `json:"skew"`
	Drift      time.Duration `json:"drift"`
	DriftFrom  time.Time     `json:"drift_from"`
	History    []timelapse.HistoryEntry
	Dry        bool `json:"dry"`
	// StoppedLab is the lab time at which the lab service was stopped at the end of the last chunk, and
	// CleanStop says that stop was confirmed. A resume after a clean stop continues the lab clock from
	// StoppedLab (nothing is skipped and the program never sees its clock go back).
	StoppedLab time.Time `json:"stopped_lab"`
	CleanStop  bool      `json:"clean_stop"`
	// Chunks counts aamsim runs of the lane; Holds and HeldReal sum the holds (the L20 pause).
	Chunks   int           `json:"chunks"`
	Holds    int           `json:"holds"`
	HeldReal time.Duration `json:"held_real"`
	// MailCarry: "~" mail labels expected in the last judged row that did not come; the next row expects them.
	MailCarry []string `json:"mail_carry,omitempty"`
	// Fired and EventErrors are the events of days not yet judged that an earlier chunk played (F1): a resumed
	// day's check must see them. After a crash they are missing, and such events read "did not fire": nothing
	// is assumed.
	Fired       map[int][]string `json:"fired,omitempty"`
	EventErrors map[int][]string `json:"event_errors,omitempty"`
}

// keepEvents copies the fired events and the event errors of the days after lastDay into the state.
func (c *controller) keepEvents(lastDay int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state.Fired, c.state.EventErrors = map[int][]string{}, map[int][]string{}
	for d, v := range c.fired {
		if d > lastDay {
			c.state.Fired[d] = append([]string(nil), v...)
		}
	}
	for d, v := range c.notes {
		if d > lastDay {
			c.state.EventErrors[d] = append([]string(nil), v...)
		}
	}
}

// loadEvents puts the fired events and event errors kept in the state (keepEvents) back, at a resume.
func (c *controller) loadEvents() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for d, v := range c.state.Fired {
		c.fired[d] = append(c.fired[d], v...)
	}
	for d, v := range c.state.EventErrors {
		c.notes[d] = append(c.notes[d], v...)
	}
}

type item struct {
	at    time.Time // nominal lab time (the lab day, the journal, the real-speed point)
	apply time.Time // lab time the item is run: at, or a little earlier for a scenario state change (H7)
	seq   int
	name  string
	fn    func() error
}

type trigger struct {
	ev     scenario.Event
	day    int       // the lab day the event is planned on (the overseer's check of that day)
	until  time.Time // the morning judgment of that day's night: a trigger not fired by then never fires
	fire   func() error
	fired  bool
	name   string
	delay  time.Duration
	target string
}

type controller struct {
	sc          *scenario.Scenario
	scPath      string
	plan        labfile.Plan
	dry         bool
	standin     bool
	rclone      string
	aam         string // the lab build of aam.exe (-tags testseams) to install
	untilDay    int
	near        time.Duration
	afterMargin time.Duration
	quiet       time.Duration
	logw        io.Writer

	fired        map[int][]string // names of the queue items run, by lab day (the overseer's check)
	holdPID      uint32           // the lab service process suspended by the current hold (0: none)
	holdTaskOff  bool             // the current hold disabled the watchdog task
	holdVSS      bool             // the current hold gave VSS back to the machine (a vss_disabled event is on)
	chunkStart   time.Time
	dayRealStart time.Time

	env     *actors.Env
	tl      *timelapse.Controller
	jw      *journal.Writer
	office  *office.Actor
	nas     *actors.NAS
	cloud   *actors.Cloud
	mail    *actors.Mail
	nettime *actors.Nettime
	server  *actors.Server
	oper    *actors.Operator
	obs     *actors.Observer
	led     *ledger.Ledger

	mu       sync.Mutex
	items    []*item
	iseq     int
	triggers []*trigger
	tail     *trace.Tail
	lastRec  time.Time // real time the newest trace record was seen
	openRun  bool
	stop     atomic.Bool
	state    laneState
	report   *timeline.Report
	notes    map[int][]string
	officeT0 time.Time

	productInstalled bool
	remoteNASUser    *win.WNetUser // the harness's own logon to a real NAS share (lab.nas = "remote")

	prog productWatch // what the harness sees of the lab program (H1, H3; product_windows.go)
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	dry := fs.Bool("dry", false, "play the scenario with all actors against no product (without --dry the lab build given by --aam is installed)")
	standin := fs.Bool("standin", false, "with --dry: install the clearly-marked stand-in program (NOT the product) as the lab service")
	resume := fs.Bool("resume", false, "continue from the last complete lab day")
	labRoot := fs.String("lab-root", labfile.DefaultRoots.Lab, "harness and program-data root")
	srcRoot := fs.String("src-root", labfile.DefaultRoots.Src, "source root")
	destRoot := fs.String("dest-root", labfile.DefaultRoots.Dest, "NAS share and bucket stand-in root")
	rclone := fs.String("rclone", "", "rclone.exe 1.76.0 to copy into the lane (product or stand-in)")
	aam := fs.String("aam", "", "the lab build of aam.exe (go build -tags testseams) to copy into the lane and install")
	untilDay := fs.Int("until-day", 0, "stop after judging this lab day (0: the whole lane)")
	near := fs.Duration("near", timelapse.DefaultNear, "real-speed margin before schedule points and events (lab time); shorter only for quick dry checks")
	after := fs.Duration("after", 0, "real-speed margin after schedule points and events (lab time; 0: as --near); dry runs only: with the product the window after a point closes when the program's heartbeat shows it saw the point")
	quiet := fs.Duration("quiet", timelapse.DefaultQuiet, "the program counts as working this long (real time) after its last trace record")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return errors.New("run needs one scenario file")
	}
	if *standin && !*dry {
		return errors.New("--standin is only for --dry runs")
	}
	sc, err := scenario.Load(fs.Arg(0))
	if err != nil {
		return err
	}
	plan, err := lanePlan(sc, labfile.Roots{Lab: *labRoot, Src: *srcRoot, Dest: *destRoot})
	if err != nil {
		return err
	}
	c := &controller{sc: sc, scPath: fs.Arg(0), plan: plan, dry: *dry, standin: *standin, rclone: *rclone, aam: *aam, untilDay: *untilDay, near: *near, afterMargin: *after, quiet: *quiet, notes: map[int][]string{}, fired: map[int][]string{}}
	return c.run(*resume)
}

func (c *controller) logf(f string, a ...any) {
	lab := ""
	if c.tl != nil {
		lab = buildinfo.TS(c.tl.Now())
	}
	fmt.Fprintf(c.logw, "%s [lab %s] %s\n", time.Now().Format("15:04:05"), lab, fmt.Sprintf(f, a...))
}

func (c *controller) statePath() string   { return filepath.Join(c.plan.Base, "state.json") }
func (c *controller) journalPath() string { return filepath.Join(c.plan.Base, "journal.jsonl") }

func (c *controller) run(resume bool) (err error) {
	p := c.plan
	// 1. Safety before anything is made.
	settings := p.Settings()
	prog := labfile.Program{Wake: c.sc.Program.Wake, Shutdown: c.sc.Program.Shutdown, NASRemote: c.sc.Lab.NAS == "remote"}
	if prog.NASRemote {
		settings.NASLocalOK = false
	}
	if err := labfile.CheckSafety(settings, prog); err != nil {
		return err
	}
	admin := win.IsAdmin()
	if !admin && !c.dry {
		return errors.New("a product lane needs an elevated harness (administrator)")
	}
	if c.standin && !admin {
		return errors.New("--standin installs a service and needs an elevated harness")
	}
	// 2. State.
	if b, rerr := os.ReadFile(c.statePath()); rerr == nil {
		if !resume {
			return fmt.Errorf("lane %s has state at %s: use --resume, or `aamsim cleanup %s --purge` to start again", p.Lane, c.statePath(), p.Lane)
		}
		if err := json.Unmarshal(b, &c.state); err != nil {
			return fmt.Errorf("state: %w", err)
		}
		c.loadEvents()
	} else if resume {
		return fmt.Errorf("--resume: no state at %s", c.statePath())
	}
	for _, d := range []string{p.Base, p.Home, p.Bin, p.Results, p.Quarantine, filepath.Dir(p.Source)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	lf, err := os.OpenFile(filepath.Join(p.Results, "aamsim.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer lf.Close()
	c.logw = io.MultiWriter(os.Stdout, lf)
	c.logf("aamsim run %s lane %s (%s) dry=%v standin=%v admin=%v resume=%v", c.scPath, p.Lane, p.Short, c.dry, c.standin, admin, resume)

	c.led, err = ledger.Open(actors.LedgerPath(p), actors.GuardFor(p))
	if err != nil {
		return err
	}
	// 3. Cleanup always runs on the way out, whatever happened.
	defer func() {
		c.closeActors()
		if c.tl != nil && !c.dry {
			st, _, _ := win.ServiceState(c.plan.ServiceName)
			c.state.StoppedLab = c.tl.Now()
			c.state.CleanStop = st == "" || st == "stopped"
			c.state.Holds += c.tl.Holds
			c.state.HeldReal += c.tl.Held
			c.keepEvents(c.state.LastDay)
			b, _ := json.MarshalIndent(c.state, "", "  ")
			_ = labfile.WriteAtomic(c.statePath(), b)
			c.logf("chunk end: lab service %q, clean stop %v at lab %s; this chunk %v real, %d holds (%v)",
				st, c.state.CleanStop, buildinfo.TS(c.state.StoppedLab), time.Since(c.chunkStart).Round(time.Second), c.tl.Holds, c.tl.Held.Round(time.Second))
		}
		lines, cerr := actors.Cleanup(p, false, c.logf)
		c.logf("cleanup: %d entries, error %v", len(lines), cerr)
		_ = c.led.Close()
		if err == nil {
			err = cerr
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() { <-sig; c.logf("interrupt: stopping after the current step"); c.stop.Store(true) }()

	// 4. Lab file (before any install; never rewritten after).
	if _, serr := os.Stat(p.LabFile); serr != nil {
		if err := settings.Write(p.LabFile); err != nil {
			return err
		}
		c.logf("lab file written: %s", p.LabFile)
	}

	// 5. The lab clock.
	start := c.sc.DayDate(1)
	tlEnv := timelapse.Env{
		RealNow:     time.Now,
		Sleep:       func(d time.Duration) { time.Sleep(min(d, time.Second)) },
		WriteOffset: func(d, tr time.Duration) error { return labfile.WriteOffsets(p.OffsetFile, d, tr) },
		Observe:     c.observeLapse,
		Points:      c.points,
		Log:         c.logf,
		Stop:        c.stop.Load,
	}
	if !c.dry {
		tlEnv.HoldRequested, tlEnv.Freeze, tlEnv.Thaw = c.holdRequested, c.freeze, c.thaw
	}
	real := c.sc.Lane.Time == "real"
	c.resumeFrozenService()
	if c.state.LastDay > 0 || c.state.Seeded {
		c.tl, err = timelapse.Restore(tlEnv, c.state.TrueOffset, c.state.Skew, c.state.Drift, c.state.DriftFrom, real, c.state.History)
		if err == nil && !real && c.state.CleanStop && !c.state.StoppedLab.IsZero() {
			// The lab service was stopped cleanly at StoppedLab: continue the lab clock from there, so the real
			// gap between chunks (a retry, a pause) skips no event and never moves the program's clock back.
			at := c.state.StoppedLab.Add(2 * time.Second)
			if at.Before(c.state.ResumeAt) {
				at = c.state.ResumeAt
			}
			err = c.tl.Rebase(at, "resume after a clean stop")
			c.logf("lab clock continues from the clean stop at %s", buildinfo.TS(at))
		} else if err == nil && !real {
			c.logf("no clean stop recorded: the lab clock is not rebased (it ran on with real time)")
		}
		if err == nil && !real && c.tl.Now().Before(c.state.ResumeAt) {
			c.tl.SleepUntil(c.state.ResumeAt)
		}
	} else {
		c.tl, err = timelapse.New(tlEnv, start.Add(7*time.Hour), real)
	}
	if err != nil {
		return err
	}
	c.tl.MaxSkip = 6 * time.Hour
	c.tl.Near = c.near
	c.tl.After = c.afterMargin
	if c.quiet > 0 {
		c.tl.Quiet = c.quiet
	}
	c.tl.MaxHold = 5 * time.Hour
	c.chunkStart = time.Now()
	c.state.Chunks++
	c.state.CleanStop = false // a crash before the next clean stop must not rebase

	// 6. Actors.
	if err := c.startActors(admin); err != nil {
		return err
	}
	// 7. The office: the source exists and is seeded before the product is installed and started, so the
	// first service start sees the real source (a missing source.path is only a warning to the product).
	if err := c.startOffice(); err != nil {
		return err
	}
	// 8. The product (or the stand-in).
	if err := c.install(); err != nil {
		return err
	}
	c.report, err = timeline.LoadReport(filepath.Join(p.Results, "report.json"))
	if err != nil {
		return err
	}
	if c.report.Lane == "" {
		mode := "product"
		if c.dry {
			mode = "dry (no product)"
			if c.standin {
				mode = "dry with the stand-in program (NOT the product)"
			}
		}
		*c.report = timeline.Report{Lane: p.Lane, Scenario: c.scPath, Mode: mode, Started: time.Now()}
		for _, n := range c.sc.NotImplemented() {
			c.report.Notes = append(c.report.Notes, "not available yet: "+n)
		}
		if c.dry {
			for _, n := range c.sc.NeedsProduct() {
				c.report.Notes = append(c.report.Notes, "needs the product (reported, not done, in a dry run): "+n)
			}
		}
	}
	return c.play()
}

// ---------- actors ----------

func (c *controller) startActors(admin bool) error {
	p := c.plan
	sec, err := actors.LoadOrMakeSecrets(p, admin)
	if err != nil {
		return err
	}
	if p.NASRemote {
		// The real share's password comes from the environment, in memory only: it replaces the generated
		// stand-in password for this process and is never saved (lab_secrets.json keeps the generated one).
		pw := os.Getenv(labfile.RemoteNASPasswordEnv)
		if pw == "" {
			return fmt.Errorf("remote NAS lane: %s is not set", labfile.RemoteNASPasswordEnv)
		}
		sec.NASPassword = pw
		if err := c.remoteNAS(sec); err != nil {
			return err
		}
	}
	c.obs, err = actors.OpenObserver(filepath.Join(p.Results, "observed.jsonl"))
	if err != nil {
		return err
	}
	c.jw, err = journal.Create(c.journalPath())
	if err != nil {
		return err
	}
	exe, _ := os.Executable()
	c.env = &actors.Env{Plan: p, Sc: c.sc, Ledger: c.led, Now: c.tl.Now, Journal: c.jw, Obs: c.obs, Log: c.logf,
		Dry: c.dry, Admin: admin, Secrets: sec, After: c.after, Exe: exe}
	if err := os.MkdirAll(actors.PKIDir(c.env), 0o700); err != nil {
		return err
	}
	if admin {
		if err := win.RestrictToAdmins(actors.PKIDir(c.env)); err != nil {
			return fmt.Errorf("restricting the lab CA folder: %w", err)
		}
	}
	ca, err := labca.LoadOrCreate(actors.PKIDir(c.env), p.Lane)
	if err != nil {
		return err
	}
	if c.mail, err = actors.NewMail(c.env, ca); err != nil {
		return fmt.Errorf("mail actor: %w", err)
	}
	if c.nettime, err = actors.NewNettime(c.env, ca); err != nil {
		return fmt.Errorf("internet-time actor: %w", err)
	}
	if c.cloud, err = actors.NewCloud(c.env); err != nil {
		return fmt.Errorf("cloud actor: %w", err)
	}
	// Lab virtual disks first: the NAS share folder and the source's parent folder are their mount points.
	if c.sc.Lab.NASVolumeMB > 0 {
		if err := c.vhd("nas", p.NASDir, c.sc.Lab.NASVolumeMB); err != nil {
			return fmt.Errorf("NAS virtual disk: %w", err)
		}
	}
	if c.sc.Lab.SourceVolMB > 0 {
		if err := c.vhd("src", filepath.Dir(p.Source), c.sc.Lab.SourceVolMB); err != nil {
			return fmt.Errorf("source virtual disk: %w", err)
		}
	}
	if c.sc.Lab.NAS != "remote" {
		if c.nas, err = actors.NewNAS(c.env); err != nil {
			return fmt.Errorf("NAS actor: %w", err)
		}
		if err := c.nas.Start(!c.sc.Program.Wake); err != nil && !errors.Is(err, actors.ErrNeedsAdmin) {
			return fmt.Errorf("NAS start: %w", err)
		}
	}
	c.server = actors.NewServer(c.env)
	c.server.NAS, c.server.Cloud, c.server.Mail, c.server.Nettime = c.nas, c.cloud, c.mail, c.nettime
	c.oper = actors.NewOperator(c.env)
	c.tail = &trace.Tail{Dir: filepath.Join(p.Home, "trace")}
	c.logf("actors up: mail 127.0.0.1:%d, internet time https://127.0.0.1:%d, wake 127.0.0.1:%d, NAS %s",
		p.MailPort, p.NettimePort, p.WakePort, p.NASMainUNC())
	return nil
}

// remoteNAS logs the harness on to the real NAS share (in its own logon session, with the lane's user) and
// makes the lane's main folder, as the client's own NAS folder exists before the program is installed. The
// judge reads the destination through this logon. It never touches anything outside the lane's folder.
func (c *controller) remoteNAS(sec *actors.Secrets) error {
	p := c.plan
	w := win.WNetUser{User: p.NASUser, Password: sec.NASPassword}
	if err := w.Connect(p.NASShareRoot); err != nil {
		return fmt.Errorf("remote NAS logon to %s as %s: %w", p.NASShareRoot, p.NASUser, err)
	}
	if err := os.MkdirAll(p.NASMain, 0o755); err != nil {
		return fmt.Errorf("remote NAS lane folder: %w", err)
	}
	c.remoteNASUser = &w
	return nil
}

// vhd makes (or, on resume, attaches) a lab virtual disk of mb mounted at the empty folder mount.
func (c *controller) vhd(name, mount string, mb int) error {
	if !c.env.Admin {
		return actors.ErrNeedsAdmin
	}
	dir := filepath.Join(c.plan.Base, "vhd")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, name+".vhdx")
	if _, err := os.Stat(path); err == nil {
		return c.env.Make(ledger.KindVHD, path, map[string]string{"mount": mount}, func() error { return win.AttachVHD(path) })
	}
	if err := os.MkdirAll(mount, 0o755); err != nil {
		return err
	}
	if ents, _ := os.ReadDir(mount); len(ents) > 0 {
		return fmt.Errorf("mount folder %s is not empty", mount)
	}
	err := c.env.Make(ledger.KindVHD, path, map[string]string{"mount": mount}, func() error { return win.CreateVHD(path, mb, mount) })
	if err == nil {
		c.env.Note("server", fmt.Sprintf("lab virtual disk %s (%d MB) mounted at %s", path, mb, mount))
	}
	return err
}

func (c *controller) closeActors() {
	if c.productInstalled && c.plan.TaskName != "" {
		// The watchdog task would start the service again: disabled first (cleanup removes both).
		_ = win.LabTask(c.plan.TaskName, c.plan.TaskName, false)
	}
	if (c.standin || c.productInstalled) && c.plan.ServiceName != "" {
		_ = win.StopLabService(c.plan.ServiceName, c.plan.ServiceName, time.Minute)
	}
	if c.office != nil {
		_ = c.office.Close()
	}
	if c.server != nil {
		c.server.Close()
	}
	if c.nas != nil {
		c.nas.Close()
	}
	if c.mail != nil {
		c.mail.Close()
	}
	if c.nettime != nil {
		c.nettime.Close()
	}
	if c.remoteNASUser != nil {
		// After the lab service is stopped above: the harness's own logon only.
		_ = c.remoteNASUser.Disconnect(c.plan.NASShareRoot)
	}
	if c.jw != nil {
		_ = c.jw.Close()
	}
	if c.obs != nil {
		_ = c.obs.Close()
	}
}

// install installs the lab build of the product by its real installer path under the lab names
// (install_windows.go), or in a dry run the stand-in or nothing.
func (c *controller) install() error {
	if !c.dry {
		return c.installProduct()
	}
	if !c.standin {
		c.logf("dry run: no product and no stand-in; the actors and the time-lapse run against nothing")
		return nil
	}
	return c.installStandin()
}

func copyFile(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o755)
}

func (c *controller) installStandin() error {
	p := c.plan
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	for _, n := range []string{"aamsim-standin.exe", "aamsim-nasoff.exe"} {
		if err := copyFile(filepath.Join(dir, n), filepath.Join(p.Bin, n)); err != nil {
			return fmt.Errorf("stand-in: %w", err)
		}
	}
	rc := filepath.Join(p.Bin, "rclone.exe")
	if _, err := os.Stat(rc); err != nil {
		if c.rclone == "" {
			return errors.New("stand-in: --rclone <rclone.exe> is needed")
		}
		if err := copyFile(c.rclone, rc); err != nil {
			return err
		}
	}
	type sched struct {
		Target string `json:"target"`
		At     string `json:"at"`
	}
	var ss []sched
	for _, s := range c.sc.Program.Schedules {
		ss = append(ss, sched{s.Target, s.At})
	}
	cfg := map[string]any{
		"schedules": ss, "window_start": c.sc.Program.Window.Start, "window_end": c.sc.Program.Window.End,
		"source": p.Source, "rclone": rc, "nas_ip": p.NASIP, "nas_share": p.ShareName, "nas_user": p.NASUser,
		"nas_mac": c.sc.NASMAC(), "secrets": filepath.Join(p.Secrets, actors.SecretsFile),
		"mail_addr": fmt.Sprintf("127.0.0.1:%d", p.MailPort), "mail_to": []string{"office@lab.local", "partner@lab.local"},
		"wake": c.sc.Program.Wake, "shutdown": c.sc.Program.Shutdown, "wake_wait_s": max(120, int(3*c.sc.NASBoot().Seconds())), "service_name": p.ServiceName,
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	cfgPath := filepath.Join(p.Bin, "standin.json")
	if err := os.WriteFile(cfgPath, b, 0o644); err != nil {
		return err
	}
	if st, _, _ := win.ServiceState(p.ServiceName); st == "" {
		if err := c.env.Make(ledger.KindService, p.ServiceName, map[string]string{"exe": filepath.Join(p.Bin, "aamsim-standin.exe")}, func() error {
			return win.CreateLabService(p.ServiceName, p.ServiceName, filepath.Join(p.Bin, "aamsim-standin.exe"), "-lab", p.LabFile, "-cfg", cfgPath)
		}); err != nil {
			return err
		}
	}
	if err := win.StartLabService(p.ServiceName, p.ServiceName); err != nil {
		return fmt.Errorf("start stand-in service: %w", err)
	}
	c.env.Note("server", "LAB STAND-IN (not the product) installed and started as service "+p.ServiceName)
	return nil
}

// ---------- the office ----------

func (c *controller) startOffice() error {
	p := c.plan
	if !c.state.Seeded {
		root, err := office.CreateRoot(p.Source, c.tl.Now())
		if err != nil {
			return err
		}
		a, err := office.New(root, c.jw, c.tl, c.sc, c.logw)
		if err != nil {
			return err
		}
		if err := a.Seed(); err != nil {
			return err
		}
		c.office = a
		c.state.Seeded = true
		c.officeT0 = c.tl.Now()
		c.logf("office seeded: %d files in %s", len(a.Files()), p.Source)
		return c.saveState(0, c.tl.Now())
	}
	root, err := office.OpenRoot(p.Source)
	if err != nil {
		return err
	}
	if err := c.jw.Sync(); err != nil {
		return err
	}
	j, err := journal.Load(c.journalPath())
	if err != nil {
		return err
	}
	a, err := office.New(root, c.jw, c.tl, c.sc, c.logw)
	if err != nil {
		return err
	}
	c.officeT0 = c.tl.Now()
	if err := a.Resume(j, c.officeT0); err != nil {
		return err
	}
	c.office = a
	return nil
}

// ---------- the timed queue ----------

func (c *controller) after(at time.Time, name string, fn func()) {
	c.add(at, name, func() error { fn(); return nil })
}

func (c *controller) add(at time.Time, name string, fn func() error) {
	c.addAt(at, at, name, fn)
}

// eventLead is how much earlier than its nominal time a scenario event's state change is applied (H7): the
// actor's own run time (a firewall rule, a service stop) must be over before the program's clock reaches the
// instant, so no expectation depends on a race inside one second. The journal keeps both times.
const eventLead = 10 * time.Second

// addEvent queues a scenario event's state change (start or end) eventLead before its nominal time.
func (c *controller) addEvent(at time.Time, name string, fn func() error) {
	c.addAt(at, at.Add(-eventLead), name, fn)
}

func (c *controller) addAt(at, apply time.Time, name string, fn func() error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.iseq++
	c.items = append(c.items, &item{at: at, apply: apply, seq: c.iseq, name: name, fn: fn})
	sort.SliceStable(c.items, func(i, j int) bool {
		if !c.items[i].apply.Equal(c.items[j].apply) {
			return c.items[i].apply.Before(c.items[j].apply)
		}
		return c.items[i].seq < c.items[j].seq
	})
}

func (c *controller) pop(before time.Time) *item {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) == 0 || c.items[0].apply.After(before) {
		return nil
	}
	it := c.items[0]
	c.items = c.items[1:]
	return it
}

func (c *controller) nextAt() (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) == 0 {
		return time.Time{}, false
	}
	return c.items[0].apply, true
}

// points are the real-speed points for the time-lapse: the program's schedule (in its own, possibly
// skewed, time), every queued item that is not the harness's own bookkeeping (and, for the observed window,
// those run recently), and in product lanes the program's own timers (productPoints).
func (c *controller) points(from, to time.Time) []timelapse.Point {
	at := c.sc.SchedulesAt(from) // the program's schedule as the operator has set it by then (set_schedule)
	pts := timelapse.SchedulePoints(from, to, at, "schedule", c.tl.Skew())
	c.mu.Lock()
	for _, it := range c.items {
		if itemIsPoint(it.name) && !it.at.Before(from) && it.at.Before(to) {
			pts = append(pts, timelapse.Point{At: it.at, What: it.name})
		}
	}
	for _, p := range c.prog.recent {
		if !p.At.Before(from) && p.At.Before(to) {
			pts = append(pts, p)
		}
	}
	c.mu.Unlock()
	return append(pts, c.productPoints(from, to)...)
}

// itemIsPoint: the end of a state (mail up, internet time back, a deny lifted) needs no real-speed window: the
// program finds the new state at its next own action (L20 speed work). Morning judgments and armed triggers
// are the harness's own.
func itemIsPoint(name string) bool {
	return !strings.HasPrefix(name, "morning") && !strings.HasSuffix(name, "(armed)") && !strings.HasSuffix(name, " ends")
}

// observe is called by the time-lapse controller while it decides: it reads new trace records (for the
// "working" signal and for event triggers) and looks for the lane's rclone.exe by full path. The time-lapse
// calls observeLapse, which adds what the program's database and heartbeat say and runs watchdog passes.
func (c *controller) observe() timelapse.Observation {
	var obs timelapse.Observation
	if recs, _, err := c.tail.Next(); err == nil && len(recs) > 0 {
		c.lastRec = time.Now()
		for _, r := range recs {
			if r.Edge == trace.Start && r.Step == "S1" {
				c.openRun = true
			}
			if r.Edge == trace.End && r.Step == "S10" {
				c.openRun = false
			}
			c.checkTriggers(r)
		}
	}
	obs.LastTrace = c.lastRec
	if ps, err := win.ByImage(filepath.Join(c.plan.Bin, "rclone.exe")); err == nil && len(ps) > 0 {
		obs.RcloneRunning = true
	}
	// An open run (S1 started, S10 not yet ended) counts as working for up to 20 real minutes after the
	// last record: the program may be waiting for the NAS to boot. After that a killed run does not hold
	// the clock for ever.
	svcUp := true
	if st, _, err := win.ServiceState(c.plan.ServiceName); err == nil && st != "" && st != "running" {
		svcUp = false // the run was cut off (power cut, stop): it is not working any more
		c.openRun = false
	}
	if c.openRun && svcUp && time.Since(c.lastRec) < 20*time.Minute {
		obs.RunningRow = true
		obs.Note = "open run in the trace"
	}
	return obs
}

func (c *controller) checkTriggers(r trace.Rec) {
	c.mu.Lock()
	ts := append([]*trigger(nil), c.triggers...)
	c.mu.Unlock()
	for _, t := range ts {
		if t.fired || c.tl.Now().After(t.until) {
			continue
		}
		edge := t.ev.ParamString("edge", "start")
		if r.Step != t.ev.ParamString("after_step", "") || r.Edge != edge {
			continue
		}
		if t.target != "" && r.Target != "" && r.Target != t.target {
			continue
		}
		t.fired = true
		c.logf("trigger %s: trace %s %s seen (%s)", t.name, r.Step, r.Edge, r.Target)
		if t.delay > 0 {
			time.Sleep(t.delay) // reacting to what it sees, a few real seconds later
		}
		if err := t.fire(); err != nil {
			c.eventError(t.day, t.name, err)
			continue
		}
		// Fired only once it succeeded (F1).
		c.mu.Lock()
		c.fired[t.day] = append(c.fired[t.day], t.name)
		c.mu.Unlock()
	}
}

// ---------- playing the lane ----------

func (c *controller) actorFor(actor string) func(scenario.Event, bool) error {
	switch actor {
	case "nas":
		if c.nas == nil {
			return c.remoteNASEvent
		}
		return c.nas.Apply
	case "cloud":
		return c.cloud.Apply
	case "mail":
		return c.mail.Apply
	case "nettime":
		return c.nettime.Apply
	case "server":
		return c.serverEvent
	case "clock":
		return c.clockEvent
	}
	return nil
}

// remoteNASEvent plays the NAS events that make sense for a real NAS machine (lab.nas = "remote"). Only
// "unreachable" is played: the lane's aam.exe and rclone.exe may not open TCP 445 or 139 to any address,
// so the program's port probe finds the NAS down, as when the NAS is switched off with wake off (an
// always-on NAS that is off). The block is per program: the real install on the same box and the
// harness's own logon (the judge) still reach the share. Everything else needs the stand-in.
func (c *controller) remoteNASEvent(ev scenario.Event, begin bool) error {
	if ev.Event == "damage" {
		return c.remoteNASDamage(ev.ParamInt("count", 2))
	}
	if ev.Event != "unreachable" {
		return fmt.Errorf("this lane's NAS is a real machine; nas %s is not played", ev.Event)
	}
	p := c.plan
	var errs []error
	for _, prog := range []struct{ rule, path string }{{p.Prefix + "nas_unreach_aam", filepath.Join(p.Bin, "aam.exe")}, {p.Prefix + "nas_unreach_rclone", filepath.Join(p.Bin, "rclone.exe")}} {
		if !c.env.Admin {
			return actors.ErrNeedsAdmin
		}
		if begin {
			errs = append(errs, c.env.Make(ledger.KindFirewall, prog.rule, map[string]string{"program": prog.path}, func() error {
				return win.BlockProgramPorts(prog.rule, prog.path, "445,139")
			}))
		} else {
			errs = append(errs, win.RemoveRule(prog.rule))
			c.env.Undone(ledger.KindFirewall, prog.rule, "NAS reachable again")
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	c.env.Note("nas", map[bool]string{true: "NAS unreachable for the lab program (switched off; TCP 445/139 blocked for the lane's aam.exe and rclone.exe)", false: "NAS reachable again"}[begin])
	return nil
}

func (c *controller) clockEvent(ev scenario.Event, _ bool) error {
	var err error
	switch ev.Event {
	case "ok", "fix":
		err = c.tl.Fix()
	case "jump", "back":
		def := map[string]string{"jump": "+30d", "back": "-2d"}[ev.Event]
		d, perr := scenario.ParseSpan(ev.ParamString("by", def))
		if perr != nil {
			return perr
		}
		err = c.tl.Jump(d)
	case "drift":
		d, perr := scenario.ParseSpan(ev.ParamString("per_day", "+3m"))
		if perr != nil {
			return perr
		}
		err = c.tl.Drift(d)
	case "cmos":
		t, perr := scenario.ParseDate(ev.ParamString("date", "2019-01-01"))
		if perr != nil {
			return perr
		}
		err = c.tl.SetProgramDate(t)
	}
	if err == nil {
		c.env.Note("clock", fmt.Sprintf("machine clock %s: program date now %s (internet time stays true)", ev.Event, buildinfo.TS(c.tl.ProgramNow())))
	}
	return err
}

// eventError records an event that did not happen as planned on lab day day (the day it is planned on). Every
// such record makes that day DAY INVALID (F1, oversee.CheckDay): c.notes holds only these.
func (c *controller) eventError(day int, name string, err error) {
	msg := fmt.Sprintf("%s: %v", name, err)
	switch {
	case errors.Is(err, actors.ErrNeedsProduct):
		msg = name + ": needs the product (dry run): not done"
	case errors.Is(err, actors.ErrNeedsAdmin):
		msg = name + ": needs an elevated harness: not done"
	}
	c.env.Note("harness", msg)
	c.mu.Lock()
	c.notes[day] = append(c.notes[day], msg)
	c.mu.Unlock()
}

func (c *controller) labDay(t time.Time) int {
	start := c.sc.DayDate(1)
	return int(t.Sub(start).Hours()/24) + 1
}

// scheduleDay queues lab day n's events, operator actions and its morning judgment.
func (c *controller) scheduleDay(n int, from time.Time) {
	for i, e := range c.sc.Events {
		if e.Actor == "office" {
			continue // the office actor plays its own events
		}
		fs, to, ok := c.sc.Window(e, n)
		if !ok {
			continue
		}
		e := e
		name := fmt.Sprintf("day %d events[%d] %s %s", n, i, e.Actor, e.Event)
		sp, _ := scenario.Spec(e.Actor, e.Event)
		apply := c.actorFor(e.Actor)
		if sp.NotAvailable != "" {
			c.add(fs, name, func() error { return fmt.Errorf("not available yet: %s", sp.NotAvailable) })
			continue
		}
		if c.dry && sp.NeedsProduct && !(c.standin && e.Actor == "server") {
			c.add(fs, name, func() error { return actors.ErrNeedsProduct })
			continue
		}
		if st := e.ParamString("after_step", ""); st != "" {
			// The trigger waits until the morning judgment of this day's night (was the next noon): that judgment
			// decides whether it fired, so a later fire could never be counted for its day (F1).
			t := &trigger{ev: e, day: n, until: c.sc.DayDate(n + 1).Add(c.sc.JudgeAtDuration()), name: name, target: e.ParamString("target", ""),
				delay: time.Duration(e.ParamFloat("delay_s", 0) * float64(time.Second)), fire: func() error { return apply(e, true) }}
			c.add(fs, name+" (armed)", func() error {
				c.mu.Lock()
				c.triggers = append(c.triggers, t)
				c.mu.Unlock()
				c.env.Note("harness", fmt.Sprintf("%s armed: waits for trace %s %s", name, st, e.ParamString("edge", "start")))
				return nil
			})
			continue
		}
		if fs.Before(from) {
			if sp.Kind != scenario.KindState || !to.After(from) {
				// Before this chunk's start: an earlier chunk played it and kept its outcome in the state
				// (laneState.Fired, EventErrors); if none did, the day's check reads "did not fire" (F1).
				continue
			}
			fs = from // resumed inside a state event: put the state back, then end it as planned
		}
		if fs.Equal(from) {
			c.add(fs, name, func() error { return apply(e, true) }) // put back at resume: now
		} else {
			c.addEvent(fs, name, func() error { return apply(e, true) })
		}
		if sp.Kind == scenario.KindState {
			c.addEvent(to, name+" ends", func() error { return apply(e, false) })
		}
	}
	for i, a := range c.sc.Operator.Actions {
		if a.Day != n {
			continue
		}
		at := c.sc.DayDate(n).Add(9*time.Hour + 45*time.Minute)
		if a.At != "" {
			m, _ := scenario.ParseHHMM(a.At)
			at = c.sc.DayDate(n).Add(time.Duration(m) * time.Minute)
		} else if d, err := time.ParseDuration(c.sc.Operator.ReactionDelay); err == nil {
			at = c.sc.DayDate(n).Add(c.sc.JudgeAtDuration()).Add(d)
		}
		if at.Before(from) {
			continue // as above: its outcome is in the state when an earlier chunk played it
		}
		a := a
		name := fmt.Sprintf("day %d operator[%d] %s", n, i, a.Action)
		c.add(at, name, func() error { return c.oper.Do(a) })
	}
	if n >= 2 {
		mt := c.sc.DayDate(n).Add(c.sc.JudgeAtDuration())
		if !mt.Before(from) {
			night := n - 1
			c.add(mt, fmt.Sprintf("morning %d", n), func() error { return c.morning(night) })
		}
	}
}

func (c *controller) play() error {
	from := c.tl.Now()
	first := c.state.LastDay + 1
	if first < 1 {
		first = 1
	}
	last := c.sc.Lane.Days + 1 // the morning after the last day judges its night
	// Every remaining day is queued up front; the queue is played in time order.
	c.resumeStates(first, from)
	for n := first; n <= last; n++ {
		c.scheduleDay(n, from)
	}
	end := c.sc.DayDate(last).Add(c.sc.JudgeAtDuration()).Add(time.Minute)
	for !c.stop.Load() {
		next, ok := c.nextAt()
		if !ok || next.After(end) {
			next = end
		}
		if err := c.office.Run(c.officeT0, next); err != nil {
			return fmt.Errorf("office: %w", err)
		}
		if c.stop.Load() {
			break
		}
		for {
			it := c.pop(c.tl.Now())
			if it == nil {
				break
			}
			c.logf("-> %s", it.name)
			if !it.apply.Equal(it.at) {
				c.env.Note("harness", fmt.Sprintf("%s: applied at %s, %v before its nominal time %s (H7)", it.name,
					buildinfo.TS(c.tl.Now()), it.at.Sub(c.tl.Now()).Round(time.Second), buildinfo.TS(it.at)))
			}
			d := c.labDay(it.at)
			c.mu.Lock()
			if itemIsPoint(it.name) {
				c.prog.remember(timelapse.Point{At: it.at, What: it.name}, c.tl.Now())
			}
			c.mu.Unlock()
			// An event is recorded as fired only after it returned without an error (F1); an error makes the
			// day invalid.
			if err := it.fn(); err != nil {
				c.eventError(d, it.name, err)
			} else {
				c.mu.Lock()
				c.fired[d] = append(c.fired[d], it.name)
				c.mu.Unlock()
			}
			if c.untilDay > 0 && c.state.LastDay >= c.untilDay {
				c.logf("stopping after lab day %d as asked (--until-day); resume with --resume", c.untilDay)
				return nil
			}
		}
		if !c.tl.Now().Before(end) {
			c.logf("lane finished: %d lab days; lab time skipped %v", c.sc.Lane.Days, c.tl.Skipped)
			return nil
		}
	}
	return errors.New("stopped by interrupt; resume with --resume")
}

// ---------- the morning judgment ----------

func (c *controller) saveState(lastDay int, resumeAt time.Time) error {
	tr, sk, dr, df := c.tl.Offsets()
	c.state.Lane, c.state.Scenario, c.state.Dry = c.plan.Lane, c.scPath, c.dry
	c.state.LastDay, c.state.ResumeAt = lastDay, resumeAt
	c.state.TrueOffset, c.state.Skew, c.state.Drift, c.state.DriftFrom = tr, sk, dr, df
	c.state.History = c.tl.History()
	c.keepEvents(lastDay)
	b, _ := json.MarshalIndent(c.state, "", "  ")
	return labfile.WriteAtomic(c.statePath(), b)
}

// morning judges lab night n (day n 12:00 to day n+1 12:00 as far as it has gone) and writes the day's
// row, its timeline and the report.
func (c *controller) morning(n int) error {
	p := c.plan
	if err := c.jw.Sync(); err != nil {
		return err
	}
	j, err := journal.Load(c.journalPath())
	if err != nil {
		return err
	}
	jrecs, err := readJournalRecs(c.journalPath())
	if err != nil {
		return err
	}
	nightFrom, nightTo := timeline.NightBounds(c.sc.DayDate(n))
	if now := c.tl.Now(); now.Before(nightTo) {
		nightTo = now
	}
	hist := c.tl.History()
	toLab := func(t time.Time) time.Time {
		if l, ok := timelapse.ProgramToLab(hist, t); ok {
			return l
		}
		return t
	}
	all, probs, _ := trace.ReadDir(filepath.Join(p.Home, "trace"))
	var night []trace.Rec
	for _, r := range all {
		if lt := toLab(r.TS); !lt.Before(nightFrom) && lt.Before(nightTo) {
			night = append(night, r)
		}
	}
	row := timeline.DayRow{Day: n, Date: c.sc.DayDate(n).Format("2006-01-02")}
	row.Staff = timeline.CountStaff(jrecs, c.sc.DayDate(n), c.sc.DayDate(n+1))
	for _, r := range jrecs {
		if r.Op == journal.OpNote && r.Actor != "office" && !strings.HasPrefix(r.Actor, "staff") && !r.T.Before(c.sc.DayDate(n)) && r.T.Before(nightTo) {
			row.Events = append(row.Events, r.Actor+": "+r.Note)
		}
	}
	for _, x := range c.sc.Expectations {
		if f, l, err := c.sc.EventDays(x.Day, x.Days); err == nil && n+1 >= f && n+1 <= l {
			row.Expected = append(row.Expected, "(scenario note for the morning of day "+fmt.Sprint(n+1)+") "+x.Note)
		}
	}
	for _, f := range trace.Check(night) {
		row.Trace = append(row.Trace, f.String())
	}
	for _, pr := range probs {
		if pr.Torn {
			row.Trace = append(row.Trace, pr.String())
		}
	}
	mails, _ := mailsink.Load(actors.MailDir(c.env))
	mailFrom, mailTo := timeline.MailBounds(c.sc.DayDate(n), n, c.sc.JudgeAtDuration())
	for _, m := range mails {
		if !m.LabTime.Before(mailFrom) && m.LabTime.Before(mailTo) {
			row.Mails = append(row.Mails, m.Subject)
		}
	}
	mode := c.sc.Program.Mode
	if c.standin {
		mode = "whole" // the stand-in copies the whole source
	}
	// Closed years (P191, P194): years already finished when the lane starts are never backed up by the
	// program (only by the hand first upload, which the lab does not play), so in year mode the judge does
	// not expect them. The stand-in copies the whole source, so nothing is closed for it.
	// The office's events pick their random files by the same rule (Scenario.OpenYear).
	closedBefore := 0
	if mode == "year" {
		closedBefore = c.sc.ClosedBefore()
	}
	// The product's run rows (F4), read-only through the store. A lane with the product must read them: a
	// day whose rows cannot be read is invalid, never judged from the trace instead.
	runRows := !c.dry
	var rows []labdb.RowTiming
	if runRows {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		var rerr error
		rows, rerr = labdb.ReadTimings(ctx, p.Home, c.tl.ProgramNow(), func(t time.Time) (time.Time, bool) { return timelapse.ProgramToLab(hist, t) })
		cancel()
		if rerr != nil {
			row.Invalid = append(row.Invalid, "run rows: the lab database could not be read: "+rerr.Error())
		}
	}
	judged := map[string]bool{}
	allPass := true
	for _, s := range c.sc.Program.Schedules {
		if judged[s.Target] {
			continue
		}
		judged[s.Target] = true
		t := timeline.Target{Name: s.Target}
		var start, end time.Time
		syncStarted := false
		for _, r := range night {
			if r.Target != s.Target || !strings.HasPrefix(r.Occ, s.Target+"@") {
				continue
			}
			if r.Step == "S7a" && r.Edge == trace.Start {
				syncStarted = true
			}
			lt := toLab(r.TS)
			if start.IsZero() || lt.Before(start) {
				start = lt
			}
			if lt.After(end) {
				end = lt
			}
			if !runRows {
				// Dry runs and the stand-in have no run rows: the trace words, as before F4.
				if r.Step == "S7f" && r.Edge == trace.End {
					t.Statuses = append(t.Statuses, fmt.Sprintf("%s %s %s", r.FY, r.Outcome, r.Reason))
				} else if r.Edge == trace.End && r.Outcome != "ok" && r.Outcome != "skip" {
					t.Statuses = append(t.Statuses, fmt.Sprintf("%s %s %s", r.Step, r.Outcome, r.Reason))
				}
			}
		}
		if runRows {
			t.Statuses = labdb.NightStatuses(rows, s.Target, nightFrom, nightTo)
			if strings.Contains(c.expectedStatuses(n)[s.Target], "SKIPPED_FILES") {
				// P70 (F6): the files locked across this run must be named as skipped by the product.
				if inv := c.checkSkippedNamed(&t, j, row.Date, start, end); inv != "" {
					row.Invalid = append(row.Invalid, inv)
				}
			}
		}
		dest, versions := p.CloudRoot, ""
		if s.Target == "nas" {
			dest, versions = p.NASMain, p.VersionsFor(mode)
			if c.remoteNASUser != nil {
				// Log on again (a no-op when the logon is still there) so the judge can read the real share.
				if err := c.remoteNASUser.Connect(p.NASShareRoot); err != nil {
					c.logf("remote NAS logon before judging: %v", err)
				}
			}
		}
		in := nightJudgment{J: j, Dest: dest, Versions: versions, Start: start, End: end, Mode: mode,
			ClosedBefore: closedBefore, SyncStarted: syncStarted}
		if start.IsZero() {
			// No trace record for this destination (F5): the night is still judged, as nothing lost and
			// nothing changed since the last good run; the day's expectation decides whether no run was right.
			in.NoRun, in.Start, in.End = true, nightFrom, nightTo
		}
		if !c.judgeNight(n, &t, in) {
			allPass = false
		}
		row.Targets = append(row.Targets, t)
	}
	c.mu.Lock()
	row.Notes = append(row.Notes, c.notes[n]...)
	c.mu.Unlock()
	defer c.writeDayTable()
	judgedAny := false
	for _, t := range row.Targets {
		judgedAny = judgedAny || strings.HasPrefix(t.Judge, "pass") || strings.HasPrefix(t.Judge, "fail")
	}
	switch {
	case !allPass:
		row.Judge = "differences (see below)"
	case judgedAny:
		row.Judge = "match (files)"
	default:
		row.Judge = "nothing to judge: no run seen"
	}
	if len(row.Expected) > 0 {
		row.Judge += "; expectations judged from H4"
	}
	// Timeline of the night.
	obs, _ := actors.ReadObserved(filepath.Join(p.Results, "observed.jsonl"))
	es := timeline.Merge(timeline.FromJournal(jrecs), timeline.FromTrace(all, toLab), timeline.FromObserved(obs))
	md := timeline.Markdown(fmt.Sprintf("%s, night of lab day %d (%s)", p.Lane, n, row.Date), timeline.Between(es, nightFrom, nightTo))
	tf := filepath.Join(p.Results, fmt.Sprintf("night-%02d.md", n))
	if err := os.WriteFile(tf, []byte(md), 0o644); err != nil {
		return err
	}
	row.Timeline = filepath.Base(tf)
	c.fillVerdict(n, &row, night, jrecs)
	c.report.Upsert(row)
	if err := c.report.Save(filepath.Join(p.Results, "report.json"), filepath.Join(p.Results, "report.md")); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(row, "", "  ")
	_ = os.WriteFile(filepath.Join(p.Results, fmt.Sprintf("day-%02d.json", n)), b, 0o644)
	// The lane summary (F8): the launcher prints it at each chunk end and at DONE.
	_ = os.WriteFile(filepath.Join(p.Results, "summary.txt"), []byte(c.report.Summary()+"\n"), 0o644)
	c.logf("morning of day %d: night %d judged: %s; targets %+v; mails %d; trace findings %d", n+1, n, row.Judge, row.Targets, len(row.Mails), len(row.Trace))
	return c.saveState(n, c.tl.Now())
}

func (c *controller) judgeLedgerPath(target string) string {
	return filepath.Join(c.plan.Results, "judge-ledger-"+target+".json")
}

func readJournalRecs(path string) ([]journal.Rec, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []journal.Rec
	for _, ln := range strings.Split(string(b), "\n") {
		var r journal.Rec
		if json.Unmarshal([]byte(ln), &r) == nil && r.Op != "" {
			out = append(out, r)
		}
	}
	return out, nil
}
