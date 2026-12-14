//go:build sim

// Package ledger is the cleanup ledger of one lane: every Windows object an actor creates or changes
// (share, local user, IP address, firewall rule, scheduled task, virtual disk, snapshot, ACL, service
// start type, moved file, filler file, helper process) is written here BEFORE it is made, fsynced, and
// marked done after. `aamsim cleanup <lane>` undoes every entry that is not marked undone, newest first,
// so it works after a crash of the harness at any point: an intent without a done may or may not exist,
// and undo is written to succeed either way.
//
// The ledger also refuses names the harness must never act on: objects without the aam_sim_ prefix,
// paths outside the lane's roots, addresses outside TEST-NET-1, snapshots without a GUID it recorded. The
// lab product's own objects (service, watchdog task, dashboard firewall rule, Event Log source) are accepted
// only under the lane's exact AamLab names; production names are always refused.
package ledger

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Kinds.
const (
	KindShare       = "share"        // SMB share; Name = share name
	KindUser        = "user"         // local user; Name = user name
	KindIP          = "ip"           // address on the loopback interface; Name = address
	KindFirewall    = "fwrule"       // firewall rule; Name = rule name
	KindTask        = "task"         // scheduled task; Name = task name
	KindVHD         = "vhd"          // virtual disk; Name = .vhdx path, Params["mount"]
	KindSnapshot    = "snapshot"     // shadow copy; Name = {GUID} the harness got back on creation
	KindShadowStor  = "shadowstor"   // shadow storage association on a lab volume; Name = volume
	KindStartType   = "starttype"    // service start type change; Name = service (VSS only), Params["was"]
	KindACL         = "acl"          // deny ACE; Name = path, Params["sid"], Params["ace"]
	KindMove        = "move"         // file moved away; Name = original path, Params["to"]
	KindFiller      = "filler"       // filler file; Name = path
	KindDir         = "dir"          // lab folder; Name = path (removed only by cleanup --purge)
	KindProcess     = "process"      // helper process; Name = pid, Params["image"]
	KindNetUse      = "netuse"       // SMB connection made by a lab task; Name = \\addr\share
	KindSuspend     = "suspend"      // suspended process; Name = pid, Params["image"]
	KindLimit       = "limit"        // affinity or job object on the lab service; Name = service
	KindSharePerm   = "shareperm"    // share access change; Name = share
	KindServiceStop = "service_stop" // lab service stopped by the harness; Name = service
	KindService     = "service"      // a service the harness created under the lab name (dry-run stand-in)

	// Objects the lab build of the product makes under its lab names when the harness runs `aam install`
	// (internal/app LabInit, internal/lab). Each name must equal the plan's exactly (case included); a
	// production name (AamBackup, \AAM\Watchdog, "AAM Backup Dashboard") or another lane's is refused.
	KindLabService     = "lab_service"      // the product's lab service; Name = Guard.LabService
	KindLabTask        = "lab_task"         // the product's lab watchdog task; Name = Guard.LabTask
	KindLabFirewall    = "lab_fwrule"       // the lab dashboard rule; Name = LabFirewallRule(Guard.LabService)
	KindLabEventSource = "lab_event_source" // the Event Log source; Name = Guard.LabService
)

// LabFirewallRule is the product's lab dashboard firewall rule name for a lab service (internal/lab
// Settings.FirewallRule, copied: the harness does not import the product's lab package).
func LabFirewallRule(service string) string { return "AAM Lab Dashboard " + service }

// productionObjects are names the harness may never act on, whatever the plan says.
var productionObjects = []string{"aambackup", `\aam\watchdog`, "aam backup dashboard", `.\aambackupsvc`}

// Entry states.
const (
	Intent = "intent"
	Done   = "done"
	Undone = "undone"
	Failed = "failed" // the creation failed; nothing to undo (kept for the record)
)

// Entry is one ledger line.
type Entry struct {
	Seq    int64             `json:"seq"`
	T      time.Time         `json:"t"` // real time
	Ref    int64             `json:"ref,omitempty"`
	State  string            `json:"state"`
	Kind   string            `json:"kind,omitempty"`
	Name   string            `json:"name,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	Note   string            `json:"note,omitempty"`
}

// Guard decides which names the lane may act on.
type Guard struct {
	Prefix string   // "aam_sim_L00_" or at least "aam_sim_"
	Roots  []string // lab folders of the lane; paths must lie inside one
	// LabService is the only service name the harness may stop, start, limit or kill.
	LabService string
	// LabTask is the lab product's watchdog task name (the plan's task name).
	LabTask string
}

// labObject checks a product lab object name: exactly want, want starts with AamLab, and neither is a
// production name.
func labObject(kind, name, want string) error {
	for _, prod := range productionObjects {
		if strings.EqualFold(strings.TrimSpace(name), prod) {
			return fmt.Errorf("ledger: %s %q is a production name", kind, name)
		}
	}
	if want == "" {
		return fmt.Errorf("ledger: %s %q: the lane has no lab name for it", kind, name)
	}
	if name != want {
		return fmt.Errorf("ledger: %s %q is not the lane's %q", kind, name, want)
	}
	return nil
}

// labPrefixed reports whether n is a lab product name (starts with AamLab, exact case).
func labPrefixed(n string) bool {
	return strings.HasPrefix(n, "AamLab") && !strings.EqualFold(n, "AamBackup")
}

var guidRe = regexp.MustCompile(`^\{[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}\}$`)

// Check returns an error when the entry names something outside the lane.
func (g Guard) Check(kind, name string) error {
	if name == "" {
		return errors.New("ledger: empty name")
	}
	switch kind {
	case KindShare, KindUser, KindFirewall, KindTask:
		if !strings.HasPrefix(strings.ToLower(name), "aam_sim_") {
			return fmt.Errorf("ledger: %s %q does not start with aam_sim_", kind, name)
		}
	case KindIP:
		ip := net.ParseIP(name)
		_, testnet, _ := net.ParseCIDR("192.0.2.0/24")
		if ip == nil || !testnet.Contains(ip) {
			return fmt.Errorf("ledger: address %q is not in 192.0.2.0/24", name)
		}
	case KindSnapshot:
		if !guidRe.MatchString(name) {
			return fmt.Errorf("ledger: snapshot id %q is not a GUID", name)
		}
	case KindStartType:
		if !strings.EqualFold(name, "VSS") {
			return fmt.Errorf("ledger: start type of %q: only VSS may be changed", name)
		}
	case KindLimit, KindServiceStop, KindService:
		if g.LabService == "" || !strings.EqualFold(name, g.LabService) {
			return fmt.Errorf("ledger: service %q is not the lane's lab service %q", name, g.LabService)
		}
	case KindNetUse:
		if !strings.HasPrefix(name, `\\192.0.2.`) {
			return fmt.Errorf("ledger: connection %q is not to a stand-in address", name)
		}
	case KindProcess, KindSuspend:
		// pid; the image path is checked by the caller against the lane
	case KindACL, KindMove, KindFiller, KindDir, KindVHD, KindShadowStor:
		if !g.Inside(name) {
			return fmt.Errorf("ledger: path %q is outside the lane's lab folders", name)
		}
	case KindSharePerm:
		if !strings.HasPrefix(strings.ToLower(name), "aam_sim_") {
			return fmt.Errorf("ledger: share %q does not start with aam_sim_", name)
		}
	case KindLabService, KindLabEventSource:
		if !labPrefixed(g.LabService) {
			return fmt.Errorf("ledger: %s %q: the lane's service %q is not an AamLab name", kind, name, g.LabService)
		}
		return labObject(kind, name, g.LabService)
	case KindLabTask:
		if !labPrefixed(g.LabTask) {
			return fmt.Errorf("ledger: %s %q: the lane's task %q is not an AamLab name", kind, name, g.LabTask)
		}
		return labObject(kind, name, g.LabTask)
	case KindLabFirewall:
		if !labPrefixed(g.LabService) {
			return fmt.Errorf("ledger: %s %q: the lane's service %q is not an AamLab name", kind, name, g.LabService)
		}
		return labObject(kind, name, LabFirewallRule(g.LabService))
	default:
		return fmt.Errorf("ledger: unknown kind %q", kind)
	}
	return nil
}

// Inside reports whether p lies in one of the roots (case-insensitive, cleaned, no "..").
func (g Guard) Inside(p string) bool {
	if strings.Contains(p, "..") {
		return false
	}
	cp := strings.ToLower(filepath.Clean(p))
	for _, r := range g.Roots {
		cr := strings.ToLower(filepath.Clean(r))
		if cr != "" && (cp == cr || strings.HasPrefix(cp, cr+string(filepath.Separator))) {
			return true
		}
	}
	return false
}

// Ledger is an open ledger file.
type Ledger struct {
	mu    sync.Mutex
	path  string
	f     *os.File
	seq   int64
	guard Guard
	now   func() time.Time
}

// Open opens or creates the ledger at path.
func Open(path string, g Guard) (*Ledger, error) {
	es, err := Read(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var seq int64
	for _, e := range es {
		seq = max(seq, e.Seq)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &Ledger{path: path, f: f, seq: seq, guard: g, now: time.Now}, nil
}

// Path returns the file.
func (l *Ledger) Path() string { return l.path }

// Guard returns the guard.
func (l *Ledger) Guard() Guard { return l.guard }

func (l *Ledger) append(e Entry) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	e.Seq, e.T = l.seq, l.now()
	b, err := json.Marshal(e)
	if err != nil {
		return 0, err
	}
	if _, err := l.f.Write(append(b, '\n')); err != nil {
		return 0, err
	}
	return e.Seq, l.f.Sync()
}

// Intent records that kind/name is about to be made. It refuses names outside the lane.
func (l *Ledger) Intent(kind, name string, params map[string]string) (int64, error) {
	if err := l.guard.Check(kind, name); err != nil {
		return 0, err
	}
	return l.append(Entry{State: Intent, Kind: kind, Name: name, Params: params})
}

// Mark records the outcome of an intent (Done, Failed) or its undo (Undone).
func (l *Ledger) Mark(ref int64, state, note string) error {
	_, err := l.append(Entry{Ref: ref, State: state, Note: note})
	return err
}

// Close closes the file.
func (l *Ledger) Close() error { return l.f.Close() }

// Read reads every entry; a torn last line is skipped.
func Read(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

// Outstanding returns the intents that are neither undone nor failed, newest first: what cleanup must undo.
func Outstanding(es []Entry) []Entry {
	state := map[int64]string{}
	var intents []Entry
	for _, e := range es {
		if e.State == Intent {
			intents = append(intents, e)
			state[e.Seq] = Intent
			continue
		}
		if e.Ref != 0 {
			state[e.Ref] = e.State
		}
	}
	var out []Entry
	for _, e := range intents {
		if s := state[e.Seq]; s == Intent || s == Done {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq > out[j].Seq })
	return out
}
