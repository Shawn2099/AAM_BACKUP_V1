//go:build sim && windows

package actors

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"aam/cmd/aamsim/internal/win"
	"aam/internal/sim/ledger"
	"aam/internal/sim/scenario"
)

// Server is the server-room actor (HARNESS.md section 3, "Server actor"). It acts only on the lane's lab
// service (found by name in the service manager, never by image name), the lane's own files and
// processes, lab volumes, and the VSS service's start type (restored and recorded). It never restarts or
// shuts down a machine.
type Server struct {
	e *Env
	// Other actors whose state "internet down" also changes (all stand-ins are local, so a firewall rule
	// alone would not cut them off).
	NAS     *NAS
	Cloud   *Cloud
	Mail    *Mail
	Nettime *Nettime

	mu        sync.Mutex
	job       *win.Job
	suspended uint32
	loadProcs []*exec.Cmd
}

// NewServer returns the server actor.
func NewServer(e *Env) *Server { return &Server{e: e} }

func (s *Server) svc() string { return s.e.Plan.ServiceName }

// ServicePID is the lab service's process ID from the service manager.
func (s *Server) ServicePID() (uint32, error) {
	return win.LabServicePID(s.svc(), s.e.Plan.ServiceName)
}

func (s *Server) needService() error {
	if !s.e.Admin {
		return ErrNeedsAdmin
	}
	if st, _, _ := win.ServiceState(s.svc()); st == "" {
		if s.e.Dry {
			return ErrNeedsProduct
		}
		return fmt.Errorf("the lab service %s is not installed", s.svc())
	}
	return nil
}

// PowerCut kills the lab service's whole process tree at once.
func (s *Server) PowerCut(why string) error {
	if err := s.needService(); err != nil {
		return err
	}
	pid, err := s.ServicePID()
	if err != nil {
		return err
	}
	tree, err := win.KillTree(pid)
	var names []string
	for _, p := range tree {
		names = append(names, fmt.Sprintf("%s(%d)", p.Name, p.PID))
	}
	s.e.Note("server", fmt.Sprintf("POWER CUT (%s): killed %s", why, strings.Join(names, ", ")))
	s.e.Out("server", fmt.Sprintf("lab service tree killed: %d processes", len(tree)))
	return err
}

// Apply carries out a server event.
func (s *Server) Apply(ev scenario.Event, begin bool) error {
	p := s.e.Plan
	switch ev.Event {
	case "power_cut":
		return s.PowerCut("scenario")
	case "crash":
		if err := s.needService(); err != nil {
			return err
		}
		pid, err := s.ServicePID()
		if err != nil {
			return err
		}
		s.e.Note("server", fmt.Sprintf("service process %d killed (crash)", pid))
		return win.Kill(pid)
	case "service_stop":
		return s.stop("a person stopped the service")
	case "service_start":
		return s.start("a person started the service")
	case "off":
		if begin {
			if err := s.stop("server off"); err != nil {
				return err
			}
			if err := win.LabTask(p.TaskName, p.TaskName, false); err != nil {
				s.e.Note("server", "watchdog task not disabled: "+err.Error())
			}
			return nil
		}
		return s.on()
	case "on":
		return s.on()
	case "update_restart":
		if err := s.stop("Windows Update restart: service stopped"); err != nil {
			return err
		}
		pause := time.Duration(ev.ParamFloat("pause_min", 5) * float64(time.Minute))
		at := s.e.Now().Add(pause)
		s.e.After(at, "update restart: start", func() {
			if err := s.start("Windows Update restart: service started again"); err != nil {
				s.e.Note("server", "start after the update restart failed: "+err.Error())
			}
		})
		return nil
	case "hang":
		return s.hang(begin, ev)
	case "cpu_limit":
		cores := ev.ParamInt("cores", s.e.Sc.Machine.Cores)
		if !begin {
			cores = 0
		}
		return s.affinity(cores)
	case "memory_limit":
		mb := ev.ParamInt("mb", s.e.Sc.Machine.MemoryCapMB)
		if !begin {
			mb = 0
		}
		return s.memory(mb)
	case "limits_off":
		return errorsJoin(s.affinity(0), s.memory(0))
	case "busy_disk":
		if !begin {
			s.stopLoads()
			return nil
		}
		mins := ev.ParamFloat("minutes", 60)
		return s.load(p.Source, ev.ParamInt("mb", 256), mins, false)
	case "snapshot_lost":
		if s.e.Sc.Lab.SourceVolMB == 0 {
			return fmt.Errorf("snapshot_lost needs [lab] source_volume_mb (overwrite churn only on a lab virtual disk)")
		}
		if !begin {
			s.stopLoads()
			return nil
		}
		return s.load(p.Source, ev.ParamInt("mb", 128), 60, true)
	case "source_full":
		return s.fill(p.Source, ev, begin, s.e.Sc.Lab.SourceVolMB)
	case "shadow_storage_small":
		return s.shadowStorage(ev, begin)
	case "vss_disabled":
		return s.vssDisabled(begin)
	case "competing_snapshot", "foreign_snapshot":
		return s.snapshot(ev.Event)
	case "internet_down":
		return s.internet(!begin)
	case "internet_up":
		return s.internet(true)
	case "antivirus":
		if !begin {
			return s.rcloneBack()
		}
		return s.rcloneAway()
	case "rclone_restore":
		return s.rcloneBack()
	}
	return fmt.Errorf("server event %q not handled", ev.Event)
}

func errorsJoin(errs ...error) error {
	var msgs []string
	for _, e := range errs {
		if e != nil {
			msgs = append(msgs, e.Error())
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(msgs, "; "))
}

func (s *Server) stop(why string) error {
	if err := s.needService(); err != nil {
		return err
	}
	p := s.e.Plan
	err := s.e.Make(ledger.KindServiceStop, p.ServiceName, nil, func() error { return win.StopLabService(p.ServiceName, p.ServiceName, 2*time.Minute) })
	s.e.Note("server", why)
	return err
}

func (s *Server) start(why string) error {
	if err := s.needService(); err != nil {
		return err
	}
	p := s.e.Plan
	if err := win.StartLabService(p.ServiceName, p.ServiceName); err != nil {
		return err
	}
	s.e.Undone(ledger.KindServiceStop, p.ServiceName, why)
	s.e.Note("server", why)
	return nil
}

func (s *Server) on() error {
	p := s.e.Plan
	if err := win.LabTask(p.TaskName, p.TaskName, true); err != nil {
		s.e.Note("server", "watchdog task not enabled: "+err.Error())
	}
	return s.start("server on: service started")
}

func (s *Server) hang(begin bool, ev scenario.Event) error {
	if err := s.needService(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !begin {
		if s.suspended == 0 {
			return nil
		}
		pid := s.suspended
		s.suspended = 0
		if err := win.Resume(pid); err != nil {
			return err
		}
		s.e.Undone(ledger.KindSuspend, strconv.Itoa(int(pid)), "resumed")
		s.e.Note("server", fmt.Sprintf("service process %d resumed", pid))
		return nil
	}
	pid, err := s.ServicePID()
	if err != nil {
		return err
	}
	if err := s.e.Make(ledger.KindSuspend, strconv.Itoa(int(pid)), map[string]string{"service": s.svc()}, func() error { return win.Suspend(pid) }); err != nil {
		return err
	}
	s.suspended = pid
	s.e.Note("server", fmt.Sprintf("service process %d suspended (hang)", pid))
	if m := ev.ParamFloat("minutes", 0); m > 0 {
		s.e.After(s.e.Now().Add(time.Duration(m*float64(time.Minute))), "hang ends", func() { _ = s.hang(false, ev) })
	}
	return nil
}

func (s *Server) tree() ([]win.Proc, error) {
	pid, err := s.ServicePID()
	if err != nil {
		return nil, err
	}
	all, err := win.Processes()
	if err != nil {
		return nil, err
	}
	return win.Tree(all, pid), nil
}

func (s *Server) affinity(cores int) error {
	if err := s.needService(); err != nil {
		return err
	}
	n := runtime.NumCPU()
	mask := uintptr(1)<<uint(n) - 1
	if cores > 0 && cores < n {
		mask = uintptr(1)<<uint(cores) - 1
	}
	tree, err := s.tree()
	if err != nil {
		return err
	}
	set := func() error {
		var errs []error
		for _, p := range tree {
			errs = append(errs, win.SetAffinity(p.PID, mask))
		}
		return errorsJoin(errs...)
	}
	if cores > 0 {
		err = s.e.Make(ledger.KindLimit, s.svc(), map[string]string{"what": "affinity"}, set)
	} else {
		err = set()
		s.e.Undone(ledger.KindLimit, s.svc(), "affinity lifted")
	}
	s.e.Note("server", fmt.Sprintf("CPU affinity of the lab service tree: mask %#x (%d processes)", mask, len(tree)))
	return err
}

func (s *Server) memory(mb int) error {
	if err := s.needService(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if mb == 0 {
		if s.job != nil {
			_ = s.job.SetMemory(0)
		}
		s.e.Note("server", "memory cap lifted")
		return nil
	}
	tree, err := s.tree()
	if err != nil {
		return err
	}
	return s.e.Make(ledger.KindLimit, s.svc(), map[string]string{"what": "job", "job": s.e.Plan.Prefix + "job"}, func() error {
		if s.job == nil {
			j, err := win.NewMemoryJob(s.e.Plan.Prefix+"job", mb)
			if err != nil {
				return err
			}
			s.job = j
		} else if err := s.job.SetMemory(mb); err != nil {
			return err
		}
		var errs []error
		for _, p := range tree {
			errs = append(errs, s.job.Assign(p.PID))
		}
		s.e.Note("server", fmt.Sprintf("job-object memory cap %d MB on the lab service tree (%d processes)", mb, len(tree)))
		return errorsJoin(errs...)
	})
}

// load starts a disk-load helper process (aamsim diskload) writing and reading in a lab folder.
func (s *Server) load(dir string, mb int, minutes float64, churn bool) error {
	ld := filepath.Join(filepath.Dir(dir), "aamsim_diskload")
	args := []string{"diskload", "-dir", ld, "-mb", strconv.Itoa(mb), "-minutes", fmt.Sprint(minutes)}
	if churn {
		args = append(args, "-churn")
	}
	cmd := exec.Command(s.e.Exe, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	pid := cmd.Process.Pid
	_ = s.e.Make(ledger.KindProcess, strconv.Itoa(pid), map[string]string{"image": s.e.Exe}, func() error { return nil })
	_ = s.e.Make(ledger.KindDir, ld, nil, func() error { return nil })
	s.mu.Lock()
	s.loadProcs = append(s.loadProcs, cmd)
	s.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		s.e.Undone(ledger.KindProcess, strconv.Itoa(pid), "exited")
	}()
	s.e.Note("server", fmt.Sprintf("disk load started in %s (pid %d, %d MB, %.0f min, churn %v)", ld, pid, mb, minutes, churn))
	return nil
}

func (s *Server) stopLoads() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.loadProcs {
		if c.Process != nil {
			_ = c.Process.Kill()
		}
	}
	s.loadProcs = nil
	s.e.Note("server", "disk load stopped")
}

func (s *Server) fill(dir string, ev scenario.Event, begin bool, volMB int) error {
	f := filepath.Join(filepath.Dir(dir), "_aamsim_filler.bin")
	if !begin {
		err := os.Remove(f)
		if err == nil || os.IsNotExist(err) {
			s.e.Undone(ledger.KindFiller, f, "event end")
			return nil
		}
		return err
	}
	if volMB == 0 {
		return fmt.Errorf("%s needs a lab virtual disk ([lab] source_volume_mb); refusing to fill a real volume", ev.Event)
	}
	free, _, err := win.FreeBytes(dir)
	if err != nil {
		return err
	}
	want := uint64(ev.ParamInt("free_mb", 16)) << 20
	if free <= want {
		return nil
	}
	size := int64(free - want)
	return s.e.Make(ledger.KindFiller, f, nil, func() error {
		h, err := os.Create(f)
		if err != nil {
			return err
		}
		defer h.Close()
		s.e.Note("server", fmt.Sprintf("%s: filler of %d MB leaves %d MB free", ev.Event, size>>20, want>>20))
		return h.Truncate(size)
	})
}

// sourceVolume is the lab source volume's GUID path (only lab virtual disks are ever snapshotted).
func (s *Server) sourceVolume() (string, error) {
	if s.e.Sc.Lab.SourceVolMB == 0 {
		return "", fmt.Errorf("no lab source volume ([lab] source_volume_mb)")
	}
	return win.MountVolume(filepath.Dir(s.e.Plan.Source))
}

func (s *Server) shadowStorage(ev scenario.Event, begin bool) error {
	if s.e.Sc.Lab.SourceVolMB == 0 {
		return fmt.Errorf("shadow_storage_small needs [lab] source_volume_mb: shadow storage is changed on a lab volume only")
	}
	if !s.e.Admin {
		return ErrNeedsAdmin
	}
	mount := filepath.Dir(s.e.Plan.Source)
	vol, err := win.MountVolume(mount)
	if err != nil {
		return err
	}
	if !begin {
		if err := win.DeleteShadowStorage(vol); err != nil {
			return fmt.Errorf("%w (left for cleanup, which removes it after the snapshots on it)", err)
		}
		s.e.Undone(ledger.KindShadowStor, mount, "event end")
		return nil
	}
	return s.e.Make(ledger.KindShadowStor, mount, map[string]string{"volume": vol}, func() error {
		s.e.Note("server", fmt.Sprintf("shadow storage of the lab source volume capped at %d MB", ev.ParamInt("mb", 64)))
		return win.ResizeShadowStorage(vol, ev.ParamInt("mb", 64))
	})
}

// RealInstallService is the real AAM Backup service. VSS is machine-wide: where it exists (the trial box runs the
// real 14-night install), the lab never turns VSS off (main session, 2026-12-04).
const RealInstallService = "AamBackup"

func (s *Server) vssDisabled(begin bool) error {
	if !s.e.Admin {
		return ErrNeedsAdmin
	}
	if begin {
		if err := RefuseVSSWithRealInstall(win.ServiceState); err != nil {
			s.e.Note("server", "vss_disabled refused: "+err.Error())
			return err // an event error: the day is DAY INVALID
		}
	}
	if !begin {
		es, err := ledger.Read(s.e.Ledger.Path())
		if err != nil {
			return err
		}
		for _, x := range ledger.Outstanding(es) {
			if x.Kind == ledger.KindStartType {
				if err := win.SetVSSStartType(x.Params["was"]); err != nil {
					return err
				}
				_ = s.e.Ledger.Mark(x.Seq, ledger.Undone, "restored")
				s.e.Note("server", "VSS start type restored to "+x.Params["was"])
			}
		}
		return nil
	}
	was, err := win.VSSStartType()
	if err != nil {
		return err
	}
	if was == "disabled" {
		return fmt.Errorf("VSS is already disabled on this machine; not touching it")
	}
	return s.e.Make(ledger.KindStartType, "VSS", map[string]string{"was": was}, func() error {
		s.e.Note("server", "VSS service start type set to disabled (was "+was+") and the service stopped")
		return DisableVSS()
	})
}

// DisableVSS sets the VSS start type to disabled, stops the service and checks both took effect (the event's
// effect probe: a VSS that can still make a snapshot makes the event an error, so the day is DAY INVALID, never
// a false product difference).
func DisableVSS() error {
	if err := win.SetVSSStartType("disabled"); err != nil {
		return err
	}
	if err := win.StopVSS(90 * time.Second); err != nil {
		return err
	}
	if t, err := win.VSSStartType(); err != nil || t != "disabled" {
		return fmt.Errorf("VSS start type is %q after disabling it (%v)", t, err)
	}
	return nil
}

// RefuseVSSWithRealInstall refuses vss_disabled on a machine where the real install's service exists (state is
// win.ServiceState: "" when the service does not exist). A state that cannot be read is a refusal too.
func RefuseVSSWithRealInstall(state func(string) (string, uint32, error)) error {
	st, _, err := state(RealInstallService)
	if err != nil {
		return fmt.Errorf("service %s could not be queried (%v): VSS is machine-wide, not touched", RealInstallService, err)
	}
	if st != "" {
		return fmt.Errorf("service %s exists on this machine (%s): VSS is machine-wide, the real install's snapshots must not be taken away", RealInstallService, st)
	}
	return nil
}

func (s *Server) snapshot(kind string) error {
	if !s.e.Admin {
		return ErrNeedsAdmin
	}
	if s.e.Sc.Lab.SourceVolMB == 0 {
		return fmt.Errorf("%s needs [lab] source_volume_mb: snapshots are made of a lab volume only", kind)
	}
	vol, err := s.sourceVolume()
	if err != nil {
		return err
	}
	id, err := win.CreateShadow(vol)
	if err != nil {
		return err
	}
	// Recorded at once; the ID is only known after creation.
	if err := s.e.Make(ledger.KindSnapshot, id, map[string]string{"volume": vol, "why": kind}, func() error { return nil }); err != nil {
		return err
	}
	s.e.Note("server", fmt.Sprintf("%s: shadow copy %s of %s made", kind, id, vol))
	if kind == "competing_snapshot" {
		s.e.After(s.e.Now().Add(30*time.Minute), "competing snapshot removed", func() {
			if err := win.DeleteShadow(id); err == nil {
				s.e.Undone(ledger.KindSnapshot, id, "competing snapshot removed")
				s.e.Note("server", "competing shadow copy "+id+" removed")
			}
		})
	}
	return nil
}

func (s *Server) internet(up bool) error {
	p := s.e.Plan
	var errs []error
	for _, prog := range []struct{ rule, path string }{{p.Prefix + "inet_aam", filepath.Join(p.Bin, "aam.exe")}, {p.Prefix + "inet_rclone", filepath.Join(p.Bin, "rclone.exe")}} {
		if !s.e.Admin {
			errs = append(errs, ErrNeedsAdmin)
			break
		}
		if up {
			errs = append(errs, win.RemoveRule(prog.rule))
			s.e.Undone(ledger.KindFirewall, prog.rule, "internet up")
			if p.NASRemote {
				errs = append(errs, win.RemoveRule(prog.rule+"_udp"))
				s.e.Undone(ledger.KindFirewall, prog.rule+"_udp", "internet up")
			}
		} else if p.NASRemote {
			// The NAS is a real machine on the office network, not on the internet: SMB (445) stays open, so
			// "internet down" leaves the NAS backup able to run (P166), as in an office whose line is down.
			errs = append(errs, s.e.Make(ledger.KindFirewall, prog.rule+"_udp", map[string]string{"program": prog.path}, func() error { return nil }))
			errs = append(errs, s.e.Make(ledger.KindFirewall, prog.rule, map[string]string{"program": prog.path}, func() error {
				return win.BlockProgramExceptPorts(prog.rule, prog.path, "1-444,446-65535")
			}))
		} else {
			errs = append(errs, s.e.Make(ledger.KindFirewall, prog.rule, map[string]string{"program": prog.path}, func() error { return win.BlockProgram(prog.rule, prog.path) }))
		}
	}
	// The stand-ins are on this machine and Windows Firewall does not filter local traffic, so the
	// internet's services go down by their own actors.
	ev := scenario.Event{}
	if s.Nettime != nil {
		ev.Event = NetDown
		errs = append(errs, s.Nettime.Apply(ev, !up))
	}
	if s.Mail != nil {
		ev.Event = "down"
		errs = append(errs, s.Mail.Apply(ev, !up))
	}
	if s.Cloud != nil && s.e.Admin {
		ev.Event = "unreachable"
		errs = append(errs, s.Cloud.Apply(ev, !up))
	}
	s.e.Note("server", map[bool]string{true: "internet line up", false: "internet line down"}[up])
	return errorsJoin(errs...)
}

func (s *Server) rcloneAway() error {
	p := s.e.Plan
	src := filepath.Join(p.Bin, "rclone.exe")
	to := filepath.Join(p.Quarantine, fmt.Sprintf("%d_rclone.exe", time.Now().UnixNano()))
	if err := os.MkdirAll(p.Quarantine, 0o755); err != nil {
		return err
	}
	err := s.e.Make(ledger.KindMove, src, map[string]string{"to": to}, func() error { return os.Rename(src, to) })
	if err == nil {
		s.e.Note("server", "antivirus quarantined the lane's rclone.exe")
	}
	return err
}

func (s *Server) rcloneBack() error {
	src := filepath.Join(s.e.Plan.Bin, "rclone.exe")
	es, err := ledger.Read(s.e.Ledger.Path())
	if err != nil {
		return err
	}
	for _, x := range ledger.Outstanding(es) {
		if x.Kind == ledger.KindMove && strings.EqualFold(x.Name, src) {
			if err := os.Rename(x.Params["to"], src); err != nil {
				return err
			}
			_ = s.e.Ledger.Mark(x.Seq, ledger.Undone, "restored")
			s.e.Note("server", "rclone.exe restored from quarantine")
			return nil
		}
	}
	return nil
}

// Close stops helper processes and lifts limits held in this process.
func (s *Server) Close() {
	s.stopLoads()
	s.mu.Lock()
	j, pid := s.job, s.suspended
	s.job, s.suspended = nil, 0
	s.mu.Unlock()
	if j != nil {
		_ = j.Close()
		s.e.Undone(ledger.KindLimit, s.svc(), "harness exit")
	}
	if pid != 0 {
		_ = win.Resume(pid)
		s.e.Undone(ledger.KindSuspend, strconv.Itoa(int(pid)), "harness exit")
	}
}
