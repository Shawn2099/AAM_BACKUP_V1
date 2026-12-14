//go:build sim && windows

package actors

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"

	"aam/cmd/aamsim/internal/win"
	"aam/internal/sim/labfile"
	"aam/internal/sim/ledger"
	"aam/internal/sim/nasoff"
	"aam/internal/sim/naswarm"
	"aam/internal/sim/scenario"
	"aam/internal/sim/wake"
)

// NAS is the NAS stand-in on this machine (HARNESS.md section 3, "NAS actor"):
//
//   - on:  the TEST-NET-1 address (Plan.NASIP) is on the loopback interface and the share exists;
//   - off: the share is removed, the address is removed (so TCP 445 there gets no answer) and an
//     outbound block rule for that address and port is added (Windows Firewall does not filter traffic
//     to the machine's own addresses, so the rule alone would not close the port; it is kept because it
//     closes it for any other machine and documents the state).
//
// Wake: a UDP listener on the lab wake address checks the magic packet's MAC and turns the NAS on after
// the boot delay. Shutdown: the stand-in program's signal files; the NAS goes off after the /t delay.
type NAS struct {
	e   *Env
	mac net.HardwareAddr

	mu        sync.Mutex
	on        bool
	booting   bool
	noWake    bool
	bootDelay time.Duration
	baseBoot  time.Duration
	shutMode  nasoff.Mode
	clashed   bool
	held      map[string]windows.Handle
	listener  *wake.Listener
	stop      chan struct{}
	wg        sync.WaitGroup
	Wakes     int
	Shutdowns int
}

// NasoffDir is the stand-in's folder.
func NasoffDir(e *Env) string { return filepath.Join(e.Plan.Base, "nasoff") }

// PrepareNASFolders makes the NAS root the product backs up to (p.NASMain) and nothing inside it: a real install
// has an empty (or not yet existing) root before the first run, and the product writes its marker first and
// makes _versions itself. A folder pre-made inside the root reads as a populated root without a marker and the
// target guard blocks every night (AAM-DST-10). The versions folder is made only where it lies outside the root
// (whole mode: the parent of main).
func PrepareNASFolders(p labfile.Plan, mode string) error {
	dirs := []string{p.NASMain}
	for _, v := range []string{p.NASVersions, p.VersionsFor(mode)} {
		if !underDir(p.NASMain, v) {
			dirs = append(dirs, v)
		}
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// underDir reports whether path lies inside dir (either spelling of the separator, any case).
func underDir(dir, path string) bool {
	d := strings.ToLower(strings.ReplaceAll(strings.TrimRight(dir, `\/`), "/", `\`)) + `\`
	return strings.HasPrefix(strings.ToLower(strings.ReplaceAll(path, "/", `\`)), d)
}

// NewNAS prepares the stand-in: folders, users, the stand-in program's config, the wake listener and the
// shutdown watcher. It starts in the state the lane asks for (off when the program wakes it, else on).
func NewNAS(e *Env) (*NAS, error) {
	mac, err := wake.ParseMAC(e.Sc.NASMAC())
	if err != nil {
		return nil, err
	}
	n := &NAS{e: e, mac: mac, baseBoot: e.Sc.NASBoot(), bootDelay: e.Sc.NASBoot(), shutMode: nasoff.Mode{Mode: nasoff.Accepted},
		held: map[string]windows.Handle{}, stop: make(chan struct{})}
	p := e.Plan
	if err := PrepareNASFolders(p, e.Sc.Program.Mode); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(NasoffDir(e), 0o755); err != nil {
		return nil, err
	}
	if err := nasoff.WriteMode(NasoffDir(e), n.shutMode); err != nil {
		return nil, err
	}
	cb, _ := json.Marshal(nasoff.Config{Dir: NasoffDir(e), Lane: p.Lane})
	if err := os.MkdirAll(p.Bin, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(p.Bin, nasoff.ConfigName), cb, 0o644); err != nil {
		return nil, err
	}
	if e.Admin {
		if err := e.Make(ledger.KindUser, p.NASUser, nil, func() error { return win.CreateUser(p.NASUser, e.Secrets.NASPassword) }); err != nil {
			return nil, fmt.Errorf("NAS user: %w", err)
		}
		if err := e.Make(ledger.KindUser, p.NASUser2, nil, func() error { return win.CreateUser(p.NASUser2, e.Secrets.NAS2Password) }); err != nil {
			return nil, fmt.Errorf("NAS second user: %w", err)
		}
	}
	n.listener, err = wake.Listen(fmt.Sprintf("127.0.0.1:%d", p.WakePort), mac, n.onPacket)
	if err != nil {
		return nil, fmt.Errorf("wake listener: %w", err)
	}
	n.wg.Add(1)
	go n.watchShutdowns()
	return n, nil
}

// Start puts the NAS in its starting state. First it warms the stand-in address (package naswarm): the
// product is not running a NAS night while the harness starts (first run: not installed yet; resume: after
// a morning judgment), so the address can be up for as long as the warm-up needs.
func (n *NAS) Start(on bool) error {
	if n.e.Admin {
		if _, err := naswarm.PowerOn(n.steps(func(r naswarm.Result) {
			n.e.Out("nas", "pre-warm at lane start: "+r.Summary())
			if !r.OK {
				n.e.Note("nas", "LAB FAULT (harness, not the product): pre-warm of the stand-in address failed: "+r.Summary())
			}
		})); err != nil {
			return err
		}
	}
	if on {
		return n.PowerOn("start: lane begins with the NAS on")
	}
	return n.PowerOff("start: lane begins with the NAS off")
}

// IsOn reports the state.
func (n *NAS) IsOn() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.on
}

// PowerOn brings the address and the share up.
func (n *NAS) PowerOn(why string) error {
	p := n.e.Plan
	if !n.e.Admin {
		n.e.Note("nas", "on ("+why+"): "+ErrNeedsAdmin.Error())
		return ErrNeedsAdmin
	}
	if err := win.RemoveRule(p.Prefix + "nas_off"); err == nil {
		n.e.Undone(ledger.KindFirewall, p.Prefix+"nas_off", "NAS on")
	}
	_, err := naswarm.PowerOn(n.steps(func(r naswarm.Result) {
		// Wait until the port answers, as a booting machine would.
		open := false
		for i := 0; i < 20 && !open; i++ {
			open = win.PortOpen(net.JoinHostPort(p.NASIP, "445"), 2*time.Second)
			if !open {
				time.Sleep(500 * time.Millisecond)
			}
		}
		n.mu.Lock()
		n.on, n.booting = true, false
		n.mu.Unlock()
		n.e.Out("nas", fmt.Sprintf("NAS on (%s); port 445 at %s open: %v; %s", why, p.NASIP, open, r.Summary()))
		// The product connects about 15 s after it first sees the port (5 s poll, 10 s stability wait). A
		// warm-up that failed, or took longer than that, may have let it log on to a cold address: that
		// night's NAS-03 (Win32 86) is then the lab's fault.
		if !r.OK || r.Took >= 10*time.Second {
			n.e.Note("nas", fmt.Sprintf("LAB FAULT (harness, not the product): the stand-in address was not ready at once at power-on (%s); a NAS login failure (Win32 86) this night is the lab's", r.Summary()))
		}
	}))
	return err
}

// steps are the stand-in's power-on steps (naswarm.PowerOn): the share first, then the address (from here
// port 445 answers: Windows Firewall does not filter traffic to the machine's own addresses), then the
// warm-up, and open last.
func (n *NAS) steps(open func(naswarm.Result)) naswarm.Steps {
	p := n.e.Plan
	return naswarm.Steps{
		ShareUp: func() error {
			return n.e.Make(ledger.KindShare, p.ShareName, map[string]string{"path": p.NASDir}, func() error {
				return win.CreateShare(p.ShareName, p.NASDir, p.NASUser)
			})
		},
		IPUp: func() error {
			return n.e.Make(ledger.KindIP, p.NASIP, nil, func() error { return win.AddLoopbackIP(p.NASIP) })
		},
		Warm: n.warm,
		Open: open,
	}
}

// warm runs `aamsim naswarm` as SYSTEM (the product's service account) through a one-shot task and reads
// its result. The two connections are in the ledger while the helper runs, so a killed helper leaves
// nothing that cleanup does not remove.
func (n *NAS) warm() naswarm.Result {
	p := n.e.Plan
	local, remote := `\\127.0.0.1\`+p.ShareName, p.NASUNC()
	dir := filepath.Join(p.Base, "tasks")
	out := filepath.Join(dir, "naswarm.json")
	_ = os.Remove(out)
	var seqs []int64
	for _, unc := range []string{local, remote} {
		if s, err := n.e.Ledger.Intent(ledger.KindNetUse, unc, map[string]string{"user": p.NASUser}); err == nil {
			seqs = append(seqs, s)
		}
	}
	cmd := fmt.Sprintf(`"%s" naswarm -secrets "%s" -user %s -local %s -remote %s -limit %s -out "%s"`,
		n.e.Exe, filepath.Join(p.Secrets, SecretsFile), p.NASUser, local, remote, naswarm.DefaultLimit, out)
	_, rerr := win.RunAsSystem(p.Prefix+"naswarm", dir, cmd, naswarm.DefaultLimit+3*time.Minute)
	var r naswarm.Result
	b, err := os.ReadFile(out)
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		r = naswarm.Result{Err: fmt.Sprintf("warm-up helper: %v (task: %v)", err, rerr)}
	}
	for _, s := range seqs {
		_ = n.e.Ledger.Mark(s, ledger.Undone, "warm-up helper finished (it disconnects both)")
	}
	return r
}

// PowerOff removes the share and the address and blocks the port.
func (n *NAS) PowerOff(why string) error {
	p := n.e.Plan
	if !n.e.Admin {
		n.e.Note("nas", "off ("+why+"): "+ErrNeedsAdmin.Error())
		return ErrNeedsAdmin
	}
	n.releaseHeld()
	var errs []string
	if err := win.RemoveShare(p.ShareName); err != nil {
		errs = append(errs, err.Error())
	} else {
		n.e.Undone(ledger.KindShare, p.ShareName, "NAS off")
	}
	if err := win.RemoveIP(p.NASIP); err != nil {
		errs = append(errs, err.Error())
	} else {
		n.e.Undone(ledger.KindIP, p.NASIP, "NAS off")
	}
	if err := n.e.Make(ledger.KindFirewall, p.Prefix+"nas_off", nil, func() error { return win.BlockRemote(p.Prefix+"nas_off", p.NASIP, 445) }); err != nil {
		errs = append(errs, err.Error())
	}
	closed := !win.PortOpen(net.JoinHostPort(p.NASIP, "445"), 3*time.Second)
	n.mu.Lock()
	n.on = false
	n.mu.Unlock()
	n.e.Out("nas", fmt.Sprintf("NAS off (%s); port 445 at %s closed: %v", why, p.NASIP, closed))
	if len(errs) > 0 {
		return fmt.Errorf("NAS off: %s", strings.Join(errs, "; "))
	}
	return nil
}

func (n *NAS) onPacket(pk wake.Packet) {
	n.mu.Lock()
	on, booting, noWake, delay := n.on, n.booting, n.noWake, n.bootDelay
	if pk.Valid {
		n.Wakes++
	}
	n.mu.Unlock()
	switch {
	case !pk.Valid:
		n.e.Out("nas", fmt.Sprintf("datagram from %s ignored: %s", pk.From, pk.Err))
	case on:
		n.e.Out("nas", fmt.Sprintf("wake packet for %s from %s: already on", pk.MAC, pk.From))
	case noWake:
		n.e.Out("nas", fmt.Sprintf("wake packet for %s from %s: ignored (does not wake)", pk.MAC, pk.From))
	case booting:
		n.e.Out("nas", fmt.Sprintf("wake packet for %s from %s: already booting", pk.MAC, pk.From))
	default:
		n.mu.Lock()
		n.booting = true
		n.mu.Unlock()
		n.e.Out("nas", fmt.Sprintf("wake packet for %s from %s: booting, up in %v", pk.MAC, pk.From, delay))
		n.wg.Add(1)
		go func() {
			defer n.wg.Done()
			select {
			case <-time.After(delay):
			case <-n.stop:
				return
			}
			n.mu.Lock()
			still := n.booting && !n.noWake
			n.mu.Unlock()
			if still {
				if err := n.PowerOn(fmt.Sprintf("woken by magic packet after %v", delay)); err != nil {
					n.e.Out("nas", "power on failed: "+err.Error())
				}
			}
		}()
	}
}

func (n *NAS) watchShutdowns() {
	defer n.wg.Done()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-n.stop:
			return
		case <-t.C:
		}
		calls, err := nasoff.TakeSignals(NasoffDir(n.e))
		if err != nil {
			continue
		}
		for _, c := range calls {
			n.mu.Lock()
			n.Shutdowns++
			n.mu.Unlock()
			pa, perr := nasoff.Parse(c.Args)
			n.e.Out("nas", fmt.Sprintf("shutdown stand-in called with %q: mode %s, exit %d", strings.Join(c.Args, " "), c.Mode, c.Exit))
			if perr != nil || c.Mode != nasoff.Accepted || pa.Abort {
				continue
			}
			if pa.Host != n.e.Plan.NASIP {
				n.e.Out("nas", fmt.Sprintf("shutdown aimed at %s, not the stand-in %s: ignored", pa.Host, n.e.Plan.NASIP))
				continue
			}
			delay := pa.Delay
			n.wg.Add(1)
			go func() {
				defer n.wg.Done()
				select {
				case <-time.After(delay):
				case <-n.stop:
					return
				}
				_ = n.PowerOff(fmt.Sprintf("shut down by the program's command after /t %v", delay))
			}()
		}
	}
}

func (n *NAS) setShutMode(m nasoff.Mode) error {
	n.mu.Lock()
	n.shutMode = m
	n.mu.Unlock()
	return nasoff.WriteMode(NasoffDir(n.e), m)
}

// Apply carries out a NAS event. begin is false when a state event ends.
func (n *NAS) Apply(ev scenario.Event, begin bool) error {
	p := n.e.Plan
	switch ev.Event {
	case "off":
		return n.PowerOff("scenario")
	case "on", "already_on", "always_on":
		return n.PowerOn("scenario " + ev.Event)
	case "no_wake":
		n.mu.Lock()
		n.noWake = begin
		if begin {
			n.booting = false
		}
		n.mu.Unlock()
		n.e.Note("nas", map[bool]string{true: "does not wake from now on", false: "wakes again"}[begin])
		return nil
	case "wake_late":
		n.mu.Lock()
		if begin {
			n.bootDelay = time.Duration(ev.ParamFloat("boot_s", 600) * float64(time.Second))
		} else {
			n.bootDelay = n.baseBoot
		}
		d := n.bootDelay
		n.mu.Unlock()
		n.e.Note("nas", fmt.Sprintf("boot delay %v", d))
		return nil
	case "drop":
		return n.PowerOff("dropped out mid-run")
	case "refuse_shutdown":
		if begin {
			n.e.Note("nas", "refuses shutdown")
			return n.setShutMode(nasoff.Mode{Mode: nasoff.Refused, Exit: ev.ParamInt("exit", nasoff.DefaultRefusal)})
		}
		n.e.Note("nas", "accepts shutdown again")
		return n.setShutMode(nasoff.Mode{Mode: nasoff.Accepted})
	case "stay_on":
		if begin {
			n.e.Note("nas", "accepts shutdown but stays on")
			return n.setShutMode(nasoff.Mode{Mode: nasoff.StayOn})
		}
		n.e.Note("nas", "accepts shutdown again")
		return n.setShutMode(nasoff.Mode{Mode: nasoff.Accepted})
	case "password_change":
		if !n.e.Admin {
			return ErrNeedsAdmin
		}
		pw := randPass()
		if err := win.SetPassword(p.NASUser, pw); err != nil {
			return err
		}
		n.e.Secrets.NASPassword = pw
		if err := n.e.Secrets.Save(p); err != nil {
			return err
		}
		n.e.Note("nas", "the NAS user's password was changed on the NAS (the program still has the old one)")
		return nil
	case "login_clash":
		return n.loginClash(begin)
	case "disk_fill":
		return n.diskFill(ev, begin)
	case "versions_unwritable":
		if !n.e.Admin {
			return ErrNeedsAdmin
		}
		vdir := p.VersionsFor(n.e.Sc.Program.Mode) // where the product writes it (labfile.Plan.VersionsFor)
		if begin {
			return n.e.Make(ledger.KindACL, vdir, map[string]string{"who": p.NASUser}, func() error {
				return win.Deny(vdir, p.NASUser, "(OI)(CI)(W,D,DC,AD)")
			})
		}
		if err := win.RemoveDeny(vdir, p.NASUser); err != nil {
			return err
		}
		n.e.Undone(ledger.KindACL, vdir, "event end")
		return nil
	case "share_missing":
		if !n.e.Admin {
			return ErrNeedsAdmin
		}
		if begin {
			if err := win.RemoveShare(p.ShareName); err != nil {
				return err
			}
			n.e.Undone(ledger.KindShare, p.ShareName, "share missing")
			n.e.Out("nas", "share removed while the NAS is on")
			return nil
		}
		if n.IsOn() {
			return n.e.Make(ledger.KindShare, p.ShareName, nil, func() error { return win.CreateShare(p.ShareName, p.NASDir, p.NASUser) })
		}
		return nil
	case "file_open":
		return n.fileOpen(ev, begin)
	}
	return fmt.Errorf("nas event %q not handled", ev.Event)
}

// loginClash makes (or removes) a connection to the NAS address under the other lab user in the SYSTEM
// logon session, which is the session the product's service uses (error 1219 for the product).
func (n *NAS) loginClash(begin bool) error {
	p := n.e.Plan
	if !n.e.Admin {
		return ErrNeedsAdmin
	}
	unc := `\\` + p.NASIP + `\IPC$`
	dir := filepath.Join(p.Base, "tasks")
	if begin {
		return n.e.Make(ledger.KindNetUse, unc, map[string]string{"user": p.NASUser2}, func() error {
			_, err := win.RunAsSystem(p.Prefix+"clash", dir, fmt.Sprintf(`net use %s "%s" /user:%s /persistent:no`, unc, n.e.Secrets.NAS2Password, p.NASUser2), 2*time.Minute)
			return err
		})
	}
	_, err := win.RunAsSystem(p.Prefix+"clash_end", dir, fmt.Sprintf(`net use %s /delete /y`, unc), 2*time.Minute)
	if err == nil {
		n.e.Undone(ledger.KindNetUse, unc, "event end")
	}
	return err
}

func (n *NAS) diskFill(ev scenario.Event, begin bool) error {
	p := n.e.Plan
	f := filepath.Join(p.NASDir, "_aamsim_filler.bin")
	if !begin {
		err := os.Remove(f)
		if err == nil || os.IsNotExist(err) {
			n.e.Undone(ledger.KindFiller, f, "event end")
			return nil
		}
		return err
	}
	free, total, err := win.FreeBytes(p.NASDir)
	if err != nil {
		return err
	}
	var size int64
	if pct := ev.ParamInt("percent", 0); pct > 0 {
		if n.e.Sc.Lab.NASVolumeMB == 0 {
			return fmt.Errorf("disk_fill percent needs [lab] nas_volume_mb (a lab virtual disk); refusing to fill a real volume")
		}
		used := int64(total - free)
		size = int64(total)*int64(pct)/100 - used
	} else {
		size = int64(ev.ParamInt("mb", 64)) << 20
	}
	if size <= 0 {
		n.e.Note("nas", "disk already at the level asked")
		return nil
	}
	if uint64(size) > free || (n.e.Sc.Lab.NASVolumeMB == 0 && size > 2<<30) {
		return fmt.Errorf("filler of %d MB refused (free %d MB; over 2 GB needs a lab virtual disk)", size>>20, free>>20)
	}
	return n.e.Make(ledger.KindFiller, f, nil, func() error {
		h, err := os.Create(f)
		if err != nil {
			return err
		}
		terr := h.Truncate(size)
		h.Close()
		if terr == nil {
			n.e.Note("nas", fmt.Sprintf("disk filled by %d MB", size>>20))
		}
		return terr
	})
}

func (n *NAS) fileOpen(ev scenario.Event, begin bool) error {
	p := n.e.Plan
	if !begin {
		n.releaseHeld()
		return nil
	}
	rel := ev.ParamString("path", "")
	var target string
	if rel != "" {
		target = filepath.Join(p.NASMain, filepath.FromSlash(rel))
	} else {
		var files []string
		_ = filepath.WalkDir(p.NASMain, func(path string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() && d.Name() == "_versions" {
				return filepath.SkipDir // staff files only: in year mode `_versions` is inside main
			}
			if err == nil && !d.IsDir() {
				files = append(files, path)
			}
			return nil
		})
		if len(files) == 0 {
			return fmt.Errorf("no file on the NAS to hold open")
		}
		target = files[rand.IntN(len(files))]
	}
	h, err := win.HoldExclusive(target)
	if err != nil {
		return err
	}
	n.mu.Lock()
	n.held[target] = h
	n.mu.Unlock()
	n.e.Note("nas", "a member of staff holds a file on the NAS open: "+target)
	return nil
}

func (n *NAS) releaseHeld() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for p, h := range n.held {
		_ = win.CloseHandle(h)
		delete(n.held, p)
		n.e.Note("nas", "file on the NAS released: "+p)
	}
}

// Close stops the listener and watchers and releases handles. The NAS state is left as it is; cleanup
// removes the share, address, rule and users.
func (n *NAS) Close() {
	close(n.stop)
	if n.listener != nil {
		_ = n.listener.Close()
	}
	n.wg.Wait()
	n.releaseHeld()
}
