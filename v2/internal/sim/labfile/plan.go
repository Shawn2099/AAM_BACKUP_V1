//go:build sim

package labfile

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Roots are the three lab folders of a machine. On the trial box they are C:\aam_sim, E:\aam_sim and
// F:\aam_sim; in tests they are temporary folders. Every lab path of a lane lies under one of them.
type Roots struct {
	Lab  string // harness files, lab program data (home), binaries, results
	Src  string // the source (office) tree
	Dest string // the NAS stand-in's share folder and the bucket stand-in folder
}

// DefaultRoots are the trial box's lab folders (aam_sim only: aam_lab belongs to another lane of work).
var DefaultRoots = Roots{Lab: `C:\aam_sim`, Src: `E:\aam_sim`, Dest: `F:\aam_sim`}

// Plan is every lab name, folder, port and address of one lane. One lane = one plan; two lanes on one
// machine differ in every field.
type Plan struct {
	Lane  string // scenario lane name, "L00_demo"
	Short string // "L00": the part used in Windows object names
	Index int    // 0..99: picks ports and the NAS address

	Base, Home, Bin, Results, Secrets string // under Roots.Lab
	LabFile, OffsetFile               string
	Source                            string // under Roots.Src
	NASDir, NASMain, NASVersions      string // under Roots.Dest
	CloudRoot, CloudKey               string
	Quarantine                        string // things the actors move away (rclone.exe, key file, deleted objects)

	ServiceName, TaskName string
	DashboardPort         int
	NettimePort           int
	MailPort              int
	WakePort              int
	NASIP                 string // TEST-NET-1 address added to the loopback interface while the NAS is on
	ShareName             string
	NASUser, NASUser2     string // the share login, and the other user for the login clash
	Prefix                string // aam_sim_<short>_ : every firewall rule, task and other Windows object

	// NASRemote: the NAS is a real other machine (lab.nas = "remote", set by UseRemoteNAS). NASDir is then
	// the lane's own folder on its share, NASShareRoot the \\host\share the logins go to.
	NASRemote    bool
	NASShareRoot string
}

// RemoteNASPasswordEnv names the environment variable a remote-NAS lane takes the share password from (the
// same name the product's own live NAS tests use, internal/nas/connect_test.go). The launcher sets it in
// memory for the aamsim process; it is never written to a scenario, the lab file or lab_secrets.json.
const RemoteNASPasswordEnv = "AAM_INT_NAS_PASSWORD"

// UseRemoteNAS points the plan's NAS at a real other machine: dir is the lane's own folder on its share
// (scenario.CheckRemoteNASPath has checked it: \\host\share\aam_sim...), user the share login. The product's
// nas.path is dir\main, so in whole mode `_versions` (the parent of nas.path) is still inside dir.
func (p *Plan) UseRemoteNAS(dir, user string) error {
	dir = strings.TrimRight(dir, `\`)
	parts := strings.Split(strings.TrimPrefix(dir, `\\`), `\`)
	if !strings.HasPrefix(dir, `\\`) || len(parts) < 3 || !strings.HasPrefix(strings.ToLower(parts[len(parts)-1]), "aam_sim") {
		return fmt.Errorf("remote NAS folder %q must be \\\\host\\share\\aam_sim...", dir)
	}
	if strings.TrimSpace(user) == "" {
		return errors.New("remote NAS: no user")
	}
	p.NASRemote = true
	p.NASShareRoot = `\\` + parts[0] + `\` + parts[1]
	p.NASDir = dir
	p.NASMain = dir + `\main`
	p.NASVersions = dir + `\_versions`
	p.NASUser = user
	return nil
}

// NASMainUNC is the product's nas.path: the stand-in share's main folder, or main in the remote lane folder.
func (p Plan) NASMainUNC() string {
	if p.NASRemote {
		return p.NASMain
	}
	return p.NASUNC() + `\main`
}

// PurgeRoots are the folders `cleanup --purge` removes, and the roots the ledger allows paths under (the
// harness folder, the source's parent, the NAS folder's parent; for a remote NAS the lane's own folder on the
// share, never its parent, the share). Every entry is the lane's own folder, named for the lane (PurgeAllowed).
// New roots are appended, never inserted: tests and callers index the first three.
//
// A remote-NAS lane also keeps its cloud stand-in on the destination drive, under <Dest>\<short>\cloud
// (a stand-in lane has it inside the NAS folder's parent, which is the same <Dest>\<short>). That folder is
// the fourth root: without it the ledger refused every cloud event of a remote lane (internet_down, H6).
func (p Plan) PurgeRoots() []string {
	nas := filepath.Dir(p.NASDir)
	if p.NASRemote {
		nas = p.NASDir
	}
	roots := []string{p.Base, filepath.Dir(p.Source), nas}
	if cloudLane := filepath.Dir(p.CloudRoot); !strings.EqualFold(filepath.Clean(cloudLane), filepath.Clean(nas)) {
		roots = append(roots, cloudLane)
	}
	return roots
}

// PurgeAllowed reports whether d is one of the plan's purge roots and really is the lane's own folder: the
// harness base folder, the remote lane folder on the share, or a folder named for the lane itself. A drive
// root, a share root, `aam_sim` itself or another lane's folder is never allowed, whatever the plan says.
func (p Plan) PurgeAllowed(d string) bool {
	cd := filepath.Clean(d)
	if strings.Contains(d, "..") || cd == "" || cd == "." || filepath.Dir(cd) == cd {
		return false
	}
	listed := false
	for _, r := range p.PurgeRoots() {
		if strings.EqualFold(filepath.Clean(r), cd) {
			listed = true
		}
	}
	if !listed {
		return false
	}
	switch {
	case strings.EqualFold(cd, filepath.Clean(p.Base)):
		return true
	case p.NASRemote && strings.EqualFold(cd, filepath.Clean(p.NASDir)):
		// \host\shaream_sim...: UseRemoteNAS checked the name; the share root has no folder part.
		return strings.HasPrefix(strings.ToLower(filepath.Base(cd)), "aam_sim") && !strings.EqualFold(cd, filepath.Clean(p.NASShareRoot))
	}
	return strings.EqualFold(filepath.Base(cd), p.Short)
}

var shortRe = regexp.MustCompile(`^(L[0-9]{2}[A-Za-z0-9]*)`)

// NewPlan derives the plan of a lane. index < 0 takes the two digits of the lane name ("L07_x" -> 7).
func NewPlan(lane string, index int, r Roots) (Plan, error) {
	m := shortRe.FindStringSubmatch(lane)
	if m == nil {
		return Plan{}, fmt.Errorf("lane %q: the name must start with L and two digits (L00_demo)", lane)
	}
	short := m[1]
	if len(short) > 6 {
		short = short[:6]
	}
	if index < 0 {
		index, _ = strconv.Atoi(lane[1:3])
	}
	if index < 0 || index > 99 {
		return Plan{}, fmt.Errorf("lane index %d: 0..99", index)
	}
	if r.Lab == "" || r.Src == "" || r.Dest == "" {
		return Plan{}, errors.New("all three roots are required")
	}
	base := filepath.Join(r.Lab, short)
	p := Plan{
		Lane: lane, Short: short, Index: index,
		Base: base, Home: filepath.Join(base, "home"), Bin: filepath.Join(base, "bin"),
		Results: filepath.Join(base, "results"), Secrets: filepath.Join(base, "secrets"),
		LabFile: filepath.Join(base, "lab.toml"), OffsetFile: filepath.Join(base, "clock_offset.txt"),
		Source:      filepath.Join(r.Src, short, "source"),
		NASDir:      filepath.Join(r.Dest, short, "nas"),
		CloudRoot:   filepath.Join(r.Dest, short, "cloud"),
		CloudKey:    filepath.Join(base, "secrets", "cloud_key.json"),
		Quarantine:  filepath.Join(base, "quarantine"),
		ServiceName: "AamLab_" + short, TaskName: "AamLabWatchdog_" + short,
		DashboardPort: 18400 + index, NettimePort: 18500 + index, MailPort: 18600 + index, WakePort: 18700 + index,
		NASIP:     fmt.Sprintf("192.0.2.%d", 10+index),
		ShareName: "aam_sim_" + short + "_nas",
		NASUser:   "aam_sim_nas_" + short, NASUser2: "aam_sim_nx_" + short,
		Prefix: "aam_sim_" + short + "_",
	}
	p.NASMain = filepath.Join(p.NASDir, "main")
	p.NASVersions = filepath.Join(p.NASDir, "_versions")
	return p, nil
}

// Settings returns the lab settings of the plan. The NAS is the stand-in on this machine (nas_local_ok
// with the shutdown stand-in), the bucket is the stand-in folder, and internet time is the local server.
func (p Plan) Settings() Settings {
	return Settings{
		Lane: p.Lane, ServiceName: p.ServiceName, TaskName: p.TaskName, Home: p.Home,
		DashboardPort: p.DashboardPort, ClockOffsetFile: p.OffsetFile,
		NettimeURL: fmt.Sprintf("https://127.0.0.1:%d/", p.NettimePort),
		NettimeCA:  filepath.Join(p.Base, "pki", "lab_ca.pem"),
		NASLocalOK: true, ShutdownExe: filepath.Join(p.Bin, "aamsim-nasoff.exe"),
		WakeAddr:  fmt.Sprintf("127.0.0.1:%d", p.WakePort),
		CloudRoot: p.CloudRoot, MailCA: filepath.Join(p.Base, "pki", "lab_ca.pem"),
	}
}

// NASUNC is the share as the product reaches it.
func (p Plan) NASUNC() string { return `\\` + p.NASIP + `\` + p.ShareName }

// ---------- safety pairings (HARNESS.md "Lab build safety") ----------

// Program is what the safety check needs from the lane's program settings.
type Program struct {
	Wake, Shutdown bool
	// NASRemote: the lane's NAS is a real other machine (P146: the development PC), not the stand-in.
	NASRemote bool
}

// productionNames may never appear as a lab name or folder.
var productionNames = []string{"AamBackup"}

// CheckSafety refuses a lab file and program settings that could let the lab touch production or send a
// shutdown to a real machine. It is called before any install and before every resume. Rules:
//
//  1. Every key is set except the ones that may be empty (nettime_url/nettime_ca for real-time lanes,
//     cloud_root for a real bucket, mail_ca for a real mail server).
//  2. nas_local_ok needs shutdown_exe, and shutdown_exe is never the real shutdown.exe.
//  3. A lane whose NAS is a real other machine has wake AND shutdown off in the program settings AND
//     the stand-in set: two separate things would have to fail before a shutdown could reach it.
//  4. Lab names are never production names: service and task names start with AamLab, never AamBackup;
//     home is not C:\AAMBackup or %ProgramData%\AAM and lies in an aam_sim or aam_lab folder.
//  5. The wake address is a loopback address (the packet never leaves the machine).
//  6. Every lab path is absolute.
func CheckSafety(s Settings, prog Program) error {
	var errs []string
	add := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }
	for k, v := range map[string]string{"lane": s.Lane, "service_name": s.ServiceName, "task_name": s.TaskName, "home": s.Home, "clock_offset_file": s.ClockOffsetFile} {
		if strings.TrimSpace(v) == "" {
			add("%s is empty", k)
		}
	}
	if s.DashboardPort <= 0 || s.DashboardPort > 65535 {
		add("dashboard_port %d is not a port", s.DashboardPort)
	} else if s.DashboardPort == 8443 {
		add("dashboard_port 8443 is the production port")
	}
	if s.NASLocalOK && strings.TrimSpace(s.ShutdownExe) == "" {
		add("nas_local_ok is set but shutdown_exe is empty: the real shutdown.exe could be aimed at this machine")
	}
	if s.ShutdownExe != "" && strings.EqualFold(filepath.Base(s.ShutdownExe), "shutdown.exe") {
		add("shutdown_exe %q is the real shutdown.exe", s.ShutdownExe)
	}
	if prog.NASRemote {
		if prog.Wake || prog.Shutdown {
			add("the NAS is a real other machine: wake and shutdown must both be off in the program settings (wake=%v shutdown=%v)", prog.Wake, prog.Shutdown)
		}
		if strings.TrimSpace(s.ShutdownExe) == "" {
			add("the NAS is a real other machine: the shutdown stand-in must still be set")
		}
	}
	if (prog.Wake || prog.Shutdown) && !s.NASLocalOK && !prog.NASRemote {
		add("wake or shutdown is on but nas_local_ok is off: the stand-in NAS on this machine would be refused")
	}
	for _, n := range []struct{ k, v string }{{"service_name", s.ServiceName}, {"task_name", s.TaskName}} {
		for _, prod := range productionNames {
			if strings.EqualFold(n.v, prod) {
				add("%s %q is a production name", n.k, n.v)
			}
		}
		if n.v != "" && !strings.HasPrefix(strings.ToLower(n.v), "aamlab") {
			add("%s %q must start with AamLab", n.k, n.v)
		}
	}
	if s.Home != "" {
		h := strings.ToLower(filepath.Clean(s.Home))
		if strings.HasPrefix(h, `c:\aambackup`) || strings.Contains(h, `\programdata\aam`) {
			add("home %q is a production folder", s.Home)
		}
		if !hasSegment(h, "aam_sim") && !hasSegment(h, "aam_lab") {
			add("home %q is not inside an aam_sim or aam_lab folder", s.Home)
		}
	}
	for k, v := range map[string]string{"home": s.Home, "clock_offset_file": s.ClockOffsetFile, "shutdown_exe": s.ShutdownExe, "cloud_root": s.CloudRoot, "nettime_ca": s.NettimeCA, "mail_ca": s.MailCA} {
		if v != "" && !isAbs(v) {
			add("%s %q is not an absolute path", k, v)
		}
	}
	if s.WakeAddr != "" {
		host, port, err := net.SplitHostPort(s.WakeAddr)
		ip := net.ParseIP(host)
		if err != nil || ip == nil || !ip.IsLoopback() || port == "" {
			add("wake_addr %q must be a loopback address with a port", s.WakeAddr)
		}
	} else if prog.Wake {
		add("wake is on but wake_addr is empty: the packet would go to the real network")
	}
	if (s.NettimeURL == "") != (s.NettimeCA == "") {
		add("nettime_url and nettime_ca go together")
	}
	if s.NettimeURL != "" && !strings.HasPrefix(s.NettimeURL, "https://127.") {
		add("nettime_url %q must be https on a loopback address", s.NettimeURL)
	}
	if len(errs) > 0 {
		return errors.New("lab safety check refused:\n  " + strings.Join(errs, "\n  "))
	}
	return nil
}

func hasSegment(p, seg string) bool {
	for _, s := range strings.FieldsFunc(p, func(r rune) bool { return r == '\\' || r == '/' }) {
		if s == seg {
			return true
		}
	}
	return false
}

// isAbs accepts Windows absolute paths on any OS (the file is for a Windows service).
func isAbs(p string) bool {
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	return strings.HasPrefix(p, `\\`) || filepath.IsAbs(p)
}

// VersionsFor is the `_versions` folder the product writes for a scenario's mode (nas.VersionsRoot, spec 12
// s6.7): in year mode (config source.mode "fy") it is inside the NAS main folder, which is nas.path; in
// whole mode (whole_drive) it is the parent of nas.path, the share root.
func (p Plan) VersionsFor(mode string) string {
	if mode == "year" {
		if p.NASRemote {
			return p.NASMain + `\_versions`
		}
		return filepath.Join(p.NASMain, "_versions")
	}
	return p.NASVersions
}
