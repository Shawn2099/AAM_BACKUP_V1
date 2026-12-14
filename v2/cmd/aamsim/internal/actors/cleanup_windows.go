//go:build sim && windows

package actors

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"aam/cmd/aamsim/internal/win"
	"aam/internal/sim/labfile"
	"aam/internal/sim/ledger"
	"aam/internal/sim/rehearse"
)

// LedgerPath is the lane's cleanup ledger.
func LedgerPath(p labfile.Plan) string { return filepath.Join(p.Base, "ledger.jsonl") }

// GuardFor returns the ledger guard of a plan.
func GuardFor(p labfile.Plan) ledger.Guard {
	return rehearse.GuardFor(p) // one definition: the dry play (internal/sim/rehearse) checks the same guard
}

// Cleanup undoes every outstanding ledger entry of the lane, newest first. It needs only the plan, so it
// works after a crash of the harness. Each undo tolerates the object being gone already. It returns one
// line per entry. purge also removes the lane's folders (they hold the destinations and results, which a
// resume needs, so they stay by default).
func Cleanup(p labfile.Plan, purge bool, log func(string, ...any)) ([]string, error) {
	l, err := ledger.Open(LedgerPath(p), GuardFor(p))
	if err != nil {
		return nil, err
	}
	defer l.Close()
	es, err := ledger.Read(LedgerPath(p))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var lines []string
	var failed int
	seen := map[string]bool{}
	// Newest first, except that shadow-storage associations go after every snapshot on them and the lab
	// virtual disks are detached last (fillers and snapshots on them are removed before).
	out := ledger.Outstanding(es)
	rank := func(k string) int {
		switch k {
		case ledger.KindShadowStor:
			return 1
		case ledger.KindVHD:
			return 2
		}
		return 0
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i].Kind) < rank(out[j].Kind) })
	for _, x := range out {
		key := x.Kind + "|" + strings.ToLower(x.Name)
		var uerr error
		if seen[key] && x.Kind != ledger.KindMove {
			// Same object recorded several times (e.g. the NAS address at each wake): undone once.
			_ = l.Mark(x.Seq, ledger.Undone, "duplicate of a newer entry")
			continue
		}
		seen[key] = true
		if gerr := l.Guard().Check(x.Kind, x.Name); gerr != nil {
			uerr = fmt.Errorf("refused by the guard: %w", gerr)
		} else {
			uerr = undo(p, x, purge)
		}
		line := fmt.Sprintf("%-12s %-45s ", x.Kind, x.Name)
		if uerr != nil {
			failed++
			line += "FAILED: " + uerr.Error()
		} else {
			line += "removed"
			_ = l.Mark(x.Seq, ledger.Undone, "cleanup")
		}
		lines = append(lines, line)
		if log != nil {
			log("cleanup: %s", line)
		}
	}
	// Lab objects not in the ledger but named for the lane (from a run whose ledger was lost) are listed,
	// not touched: the guard refuses to remove what was not recorded.
	if purge {
		for _, d := range p.PurgeRoots() {
			// A remote NAS lane folder (\\host\share\aam_sim...) was checked by labfile.UseRemoteNAS.
			if !p.PurgeAllowed(d) || (!strings.Contains(strings.ToLower(d), `\aam_sim\`) && !(p.NASRemote && d == p.NASDir)) {
				lines = append(lines, "purge refused for "+d)
				continue
			}
			if d == p.Base {
				// Keep the ledger itself until the end; remove everything else.
				ents, _ := os.ReadDir(d)
				for _, e := range ents {
					if e.Name() != filepath.Base(LedgerPath(p)) {
						_ = os.RemoveAll(filepath.Join(d, e.Name()))
					}
				}
				continue
			}
			if err := os.RemoveAll(d); err != nil {
				lines = append(lines, "purge "+d+": "+err.Error())
			} else {
				lines = append(lines, "purged "+d)
			}
		}
	}
	if failed > 0 {
		return lines, fmt.Errorf("%d cleanup steps failed", failed)
	}
	return lines, nil
}

func undo(p labfile.Plan, x ledger.Entry, purge bool) error {
	switch x.Kind {
	case ledger.KindShare:
		return win.RemoveShare(x.Name)
	case ledger.KindUser:
		return win.DeleteUser(x.Name)
	case ledger.KindIP:
		return win.RemoveIP(x.Name)
	case ledger.KindFirewall:
		return win.RemoveRule(x.Name)
	case ledger.KindTask:
		return win.DeleteTask(x.Name)
	case ledger.KindVHD:
		return win.DetachVHD(x.Name)
	case ledger.KindSnapshot:
		return win.DeleteShadow(x.Name)
	case ledger.KindShadowStor:
		if v := x.Params["volume"]; v != "" {
			return win.DeleteShadowStorage(v)
		}
		return nil
	case ledger.KindStartType:
		if w := x.Params["was"]; w != "" {
			return win.SetVSSStartType(w)
		}
		return fmt.Errorf("no recorded start type")
	case ledger.KindACL:
		who := x.Params["who"]
		if who == "" {
			return fmt.Errorf("no recorded account")
		}
		if _, err := os.Stat(x.Name); os.IsNotExist(err) {
			return nil
		}
		return win.RemoveDeny(x.Name, who)
	case ledger.KindMove:
		to := x.Params["to"]
		if _, err := os.Stat(to); os.IsNotExist(err) {
			return nil // already back, or never moved
		}
		if _, err := os.Stat(x.Name); err == nil {
			return fmt.Errorf("%s exists again; the moved copy stays at %s", x.Name, to)
		}
		return os.Rename(to, x.Name)
	case ledger.KindFiller:
		if err := os.Remove(x.Name); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	case ledger.KindDir:
		if purge {
			return os.RemoveAll(x.Name)
		}
		return nil
	case ledger.KindProcess:
		pid, err := strconv.Atoi(x.Name)
		if err != nil {
			return err
		}
		procs, err := win.ByImage(x.Params["image"])
		if err != nil {
			return err
		}
		for _, pr := range procs {
			if int(pr.PID) == pid {
				return win.Kill(pr.PID)
			}
		}
		return nil // gone; a recycled PID with another image is never touched
	case ledger.KindSuspend:
		pid, err := strconv.Atoi(x.Name)
		if err != nil {
			return err
		}
		if _, cur, _ := win.ServiceState(p.ServiceName); int(cur) == pid {
			return win.Resume(uint32(pid))
		}
		return nil
	case ledger.KindLimit:
		if x.Params["what"] == "job" {
			if j, err := win.OpenJob(x.Params["job"]); err == nil {
				defer j.Close()
				return j.SetMemory(0)
			}
			return nil
		}
		if _, pid, _ := win.ServiceState(p.ServiceName); pid != 0 {
			all, _ := win.Processes()
			mask := uintptr(1)<<uint(numCPU()) - 1
			for _, pr := range win.Tree(all, pid) {
				_ = win.SetAffinity(pr.PID, mask)
			}
		}
		return nil
	case ledger.KindNetUse:
		_, err := win.RunAsSystem(p.Prefix+"netuse_del", filepath.Join(p.Base, "tasks"), "net use "+x.Name+" /delete /y", 2*time.Minute)
		if err != nil && strings.Contains(err.Error(), "2250") { // the connection does not exist
			return nil
		}
		return err
	case ledger.KindServiceStop:
		return nil // the lab service is removed with the lab install (H2), or restarted by the next resume
	case ledger.KindService:
		return win.DeleteLabService(x.Name, p.ServiceName)
	case ledger.KindLabTask:
		return win.DeleteLabTask(x.Name, p.TaskName)
	case ledger.KindLabService:
		return win.DeleteLabService(x.Name, p.ServiceName)
	case ledger.KindLabFirewall:
		return win.RemoveLabDashboardRule(x.Name, p.ServiceName)
	case ledger.KindLabEventSource:
		return win.RemoveLabEventSource(x.Name, p.ServiceName)
	case ledger.KindSharePerm:
		return nil
	}
	return fmt.Errorf("unknown kind %q", x.Kind)
}

func numCPU() int { return runtimeNumCPU() }

var runtimeNumCPU = runtime.NumCPU
