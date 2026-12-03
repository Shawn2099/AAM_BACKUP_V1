//go:build sim && windows

package win

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Proc is one process.
type Proc struct {
	PID, PPID uint32
	Name      string // image name, "rclone.exe"
	Image     string // full path ("" when it cannot be read)
	Created   time.Time
}

// Processes lists every process with its full image path where readable.
func Processes() ([]Proc, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var out []Proc
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		p := Proc{PID: e.ProcessID, PPID: e.ParentProcessID, Name: windows.UTF16ToString(e.ExeFile[:])}
		p.Image, p.Created = imageAndStart(p.PID)
		out = append(out, p)
	}
	return out, nil
}

func imageAndStart(pid uint32) (string, time.Time) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", time.Time{}
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	img := ""
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
		img = windows.UTF16ToString(buf[:n])
	}
	var c, x, k, u windows.Filetime
	var t time.Time
	if windows.GetProcessTimes(h, &c, &x, &k, &u) == nil {
		t = time.Unix(0, c.Nanoseconds())
	}
	return img, t
}

// Tree returns pid and every descendant (a child must be younger than its parent, so a recycled
// parent PID cannot adopt an unrelated process).
func Tree(all []Proc, pid uint32) []Proc {
	by := map[uint32]Proc{}
	for _, p := range all {
		by[p.PID] = p
	}
	root, ok := by[pid]
	if !ok {
		return nil
	}
	out := []Proc{root}
	for i := 0; i < len(out); i++ {
		for _, p := range all {
			if p.PPID == out[i].PID && p.PID != out[i].PID && (p.Created.IsZero() || out[i].Created.IsZero() || !p.Created.Before(out[i].Created)) {
				out = append(out, p)
			}
		}
	}
	return out
}

// ByImage returns the processes whose full image path equals image (case-insensitive). Never by name
// alone: a lane's rclone.exe is told from production's by its path.
func ByImage(image string) ([]Proc, error) {
	all, err := Processes()
	if err != nil {
		return nil, err
	}
	var out []Proc
	for _, p := range all {
		if p.Image != "" && strings.EqualFold(p.Image, image) {
			out = append(out, p)
		}
	}
	return out, nil
}

// KillTree terminates pid and all its descendants at once: every handle is opened first, then all are
// terminated, so no child outlives the parent by more than a few microseconds (a power cut, P143).
func KillTree(pid uint32) ([]Proc, error) {
	all, err := Processes()
	if err != nil {
		return nil, err
	}
	tree := Tree(all, pid)
	if len(tree) == 0 {
		return nil, fmt.Errorf("process %d not found", pid)
	}
	var hs []windows.Handle
	for _, p := range tree {
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, p.PID)
		if err == nil {
			hs = append(hs, h)
		}
	}
	var errs []error
	for _, h := range hs {
		if err := windows.TerminateProcess(h, 1); err != nil {
			errs = append(errs, err)
		}
	}
	for _, h := range hs {
		windows.CloseHandle(h)
	}
	return tree, errors.Join(errs...)
}

var (
	ntdll            = windows.NewLazySystemDLL("ntdll.dll")
	ntSuspendProcess = ntdll.NewProc("NtSuspendProcess")
	ntResumeProcess  = ntdll.NewProc("NtResumeProcess")
)

func ntCall(p *windows.LazyProc, pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_SUSPEND_RESUME, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if st, _, _ := p.Call(uintptr(h)); st != 0 {
		return fmt.Errorf("NTSTATUS 0x%x", st)
	}
	return nil
}

// Suspend suspends every thread of pid (a hang).
func Suspend(pid uint32) error { return ntCall(ntSuspendProcess, pid) }

// Resume resumes pid.
func Resume(pid uint32) error { return ntCall(ntResumeProcess, pid) }

// SetAffinity sets the processor affinity of pid (children started later inherit it).
func SetAffinity(pid uint32, mask uintptr) error {
	h, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION|windows.PROCESS_QUERY_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	k32 := windows.NewLazySystemDLL("kernel32.dll")
	r, _, e := k32.NewProc("SetProcessAffinityMask").Call(uintptr(h), mask)
	if r == 0 {
		return e
	}
	return nil
}

// Job is a job object holding the lab service's process tree under a memory cap.
type Job struct{ h windows.Handle }

// NewMemoryJob makes a job object with a total memory cap of mb.
func NewMemoryJob(name string, mb int) (*Job, error) {
	n, _ := windows.UTF16PtrFromString(name)
	h, err := windows.CreateJobObject(nil, n)
	if err != nil {
		return nil, err
	}
	j := &Job{h: h}
	return j, j.SetMemory(mb)
}

// SetMemory changes the cap (0 lifts it; a process cannot leave a job, so lifting is the undo).
func (j *Job) SetMemory(mb int) error {
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if mb > 0 {
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_JOB_MEMORY
		info.JobMemoryLimit = uintptr(mb) << 20
	}
	_, err := windows.SetInformationJobObject(j.h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	return err
}

// Assign puts pid in the job; children it starts later join it.
func (j *Job) Assign(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.AssignProcessToJobObject(j.h, h)
}

// Close lifts the cap and closes the handle.
func (j *Job) Close() error {
	_ = j.SetMemory(0)
	return windows.CloseHandle(j.h)
}

// ---------- services: the lab service only ----------

// ErrNotLab is returned for any service name other than the lane's lab service.
var ErrNotLab = errors.New("refused: not the lane's lab service")

func checkLab(name, lab string) error {
	if lab == "" || !strings.EqualFold(name, lab) || !strings.HasPrefix(strings.ToLower(name), "aamlab") {
		return fmt.Errorf("%w (%q, lab %q)", ErrNotLab, name, lab)
	}
	return nil
}

// ServiceState returns the state and process ID of a service ("" and 0 when it does not exist).
func ServiceState(name string) (string, uint32, error) {
	m, err := mgr.Connect()
	if err != nil {
		return "", 0, err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return "", 0, nil
	}
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return "", 0, err
	}
	return stateName(st.State), st.ProcessId, nil
}

func stateName(s svc.State) string {
	switch s {
	case svc.Stopped:
		return "stopped"
	case svc.StartPending:
		return "start_pending"
	case svc.StopPending:
		return "stop_pending"
	case svc.Running:
		return "running"
	case svc.Paused:
		return "paused"
	}
	return fmt.Sprintf("state_%d", s)
}

// LabServicePID returns the PID of the lab service, refusing any other name.
func LabServicePID(name, lab string) (uint32, error) {
	if err := checkLab(name, lab); err != nil {
		return 0, err
	}
	st, pid, err := ServiceState(name)
	if err != nil {
		return 0, err
	}
	if st != "running" || pid == 0 {
		return 0, fmt.Errorf("service %s is %s", name, st)
	}
	return pid, nil
}

// StopLabService stops the lab service and waits up to timeout.
func StopLabService(name, lab string, timeout time.Duration) error {
	if err := checkLab(name, lab); err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return err
	}
	defer s.Close()
	st, err := s.Control(svc.Stop)
	if err != nil && st.State != svc.Stopped {
		return err
	}
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		if q, err := s.Query(); err == nil && q.State == svc.Stopped {
			return nil
		}
	}
	return fmt.Errorf("service %s did not stop within %v", name, timeout)
}

// StartLabService starts the lab service.
func StartLabService(name, lab string) error {
	if err := checkLab(name, lab); err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return err
	}
	defer s.Close()
	return s.Start()
}

// CreateLabService installs a service under the lab name (used for the dry run's stand-in; the real lab
// product is installed by its own installer, H2).
func CreateLabService(name, lab, exe string, args ...string) error {
	if err := checkLab(name, lab); err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	if s, err := m.OpenService(name); err == nil {
		s.Close()
		return fmt.Errorf("service %s already exists", name)
	}
	s, err := m.CreateService(name, exe, mgr.Config{DisplayName: name + " (aamsim lab, not the product)", StartType: mgr.StartManual}, args...)
	if err != nil {
		return err
	}
	return s.Close()
}

// DeleteLabService stops (if needed) and deletes the lab service.
func DeleteLabService(name, lab string) error {
	if err := checkLab(name, lab); err != nil {
		return err
	}
	if st, _, _ := ServiceState(name); st == "" {
		return nil
	} else if st != "stopped" {
		_ = StopLabService(name, lab, 30*time.Second)
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return nil
	}
	defer s.Close()
	return s.Delete()
}

// ---------- disks ----------

// FreeBytes returns the free bytes of the volume holding path.
func FreeBytes(path string) (uint64, uint64, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return 0, 0, err
	}
	return free, total, nil
}

// HoldExclusive opens a file with no sharing (staff or antivirus holding it) and returns the handle.
func HoldExclusive(path string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
}

// CloseHandle closes a handle from HoldExclusive.
func CloseHandle(h windows.Handle) error { return windows.CloseHandle(h) }

// Kill terminates one process.
func Kill(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}

// OpenJob opens a named job object (cleanup after a crash of the harness lifts its cap).
func OpenJob(name string) (*Job, error) {
	n, _ := windows.UTF16PtrFromString(name)
	k32 := windows.NewLazySystemDLL("kernel32.dll")
	const jobObjectAllAccess = 0x1F001F
	r, _, e := k32.NewProc("OpenJobObjectW").Call(jobObjectAllAccess, 0, uintptr(unsafe.Pointer(n)))
	if r == 0 {
		return nil, e
	}
	return &Job{h: windows.Handle(r)}, nil
}

// checkLabTask refuses any task name other than the lane's lab task.
func checkLabTask(name, lab string) error {
	if lab == "" || name != lab || !strings.HasPrefix(name, "AamLab") {
		return fmt.Errorf("refused: task %q is not the lane's lab task %q", name, lab)
	}
	return nil
}

// DeleteLabTask removes the lab product's watchdog task; absent is fine.
func DeleteLabTask(name, lab string) error {
	if err := checkLabTask(name, lab); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf("Unregister-ScheduledTask -TaskName %s -Confirm:$false -ErrorAction SilentlyContinue", Q(name)))
	return err
}

// RemoveLabDashboardRule removes the lab product's dashboard firewall rule (made by netsh with this name);
// absent is fine. Only "AAM Lab Dashboard <lab service>" is accepted.
func RemoveLabDashboardRule(name, labService string) error {
	if err := checkLab(labService, labService); err != nil {
		return err
	}
	if name != "AAM Lab Dashboard "+labService {
		return fmt.Errorf("refused: firewall rule %q is not the lane's lab dashboard rule", name)
	}
	_, err := PS(60*time.Second, fmt.Sprintf("Get-NetFirewallRule -DisplayName %s -ErrorAction SilentlyContinue | Remove-NetFirewallRule", Q(name)))
	return err
}

// RemoveLabEventSource removes the lab product's Application Event Log source; absent is fine.
func RemoveLabEventSource(name, labService string) error {
	if err := checkLab(name, labService); err != nil {
		return err
	}
	key := `HKLM:\SYSTEM\CurrentControlSet\Services\EventLog\Application\` + name
	_, err := PS(60*time.Second, fmt.Sprintf("Remove-Item -LiteralPath %s -Recurse -ErrorAction SilentlyContinue", Q(key)))
	return err
}

// LabTask enables or disables the lab watchdog task (only a task whose name starts with AamLab and equals
// the lane's task name).
func LabTask(name, lab string, enable bool) error {
	if lab == "" || !strings.EqualFold(name, lab) || !strings.HasPrefix(strings.ToLower(name), "aamlab") {
		return fmt.Errorf("refused: task %q is not the lane's lab task %q", name, lab)
	}
	flag := "/DISABLE"
	if enable {
		flag = "/ENABLE"
	}
	_, err := Run(60*time.Second, "schtasks.exe", "/Change", "/TN", name, flag)
	return err
}
