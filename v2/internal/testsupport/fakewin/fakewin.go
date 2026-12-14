// Package fakewin is a scriptable, call-recording fake of the winsys surfaces the NAS leg
// uses: WNet connect/cancel, TCP port 445 dials, the system tool runner (shutdown), ARP
// lookup and disk free space (spec 29 s6.7, 21 s3.2, 12 s13). Test-only: imported from
// _test.go files only. It never executes anything and never reaches a real network,
// share, disk or shutdown.
package fakewin

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"aam/internal/testsupport/fakeclock"
	"aam/internal/winsys"
)

// Compile-time proof that the fake satisfies the winsys consumer interfaces (WIN-043).
var (
	_ winsys.WNet     = (*FW)(nil)
	_ winsys.Ports    = (*FW)(nil)
	_ winsys.ARP      = (*FW)(nil)
	_ winsys.DiskFree = (*FW)(nil)
)

// Surface names used in Call.Surface.
const (
	surfWNet      = "WNet"
	surfPorts     = "Ports"
	surfTool      = "Tool"
	surfARP       = "ARP"
	surfDiskFree  = "DiskFree"
	toolShutdown  = "shutdown"
	shutdownRefus = 5 // exit code of an unscripted (refused) shutdown
)

// Call is one recorded fake invocation.
type Call struct {
	Surface string   // "WNet", "Ports", "Tool", "ARP", "DiskFree"
	Name    string   // "Add", "Cancel", "Dial", tool name, "SendARP", "DiskFreeBytes"
	Args    []string // secrets (passwords) are never recorded
	At      time.Time
}

// FW is the scriptable fake. The zero value is not usable; call New.
//
// Script semantics:
//   - Ports Dial: queued answers are consumed per dial and the last one repeats once the
//     queue is exhausted (TSU-062). Unscripted dials to any address are open.
//   - WNet Add/Cancel: each scripted code is consumed once; afterwards the unscripted default
//     (success) applies again (TSU-060, WIN-013).
//   - Tool results: each scripted result is consumed once; afterwards the unscripted default
//     applies again (shutdown: exit 5, refused; other tools: exit 0; TSU-061).
type FW struct {
	mu    sync.Mutex
	clock *fakeclock.Clock

	calls []Call

	addQ    map[string][]uint32
	cancelQ map[string][]uint32
	dialQ   map[string][]bool
	toolQ   map[string][]winsys.ToolResult
	arp     map[string]string
	disk    map[string]int64
}

// New returns a fake whose recorded call times come from clock (nil: zero time).
func New(t testing.TB, clock *fakeclock.Clock) *FW {
	return &FW{
		clock:   clock,
		addQ:    map[string][]uint32{},
		cancelQ: map[string][]uint32{},
		dialQ:   map[string][]bool{},
		toolQ:   map[string][]winsys.ToolResult{},
		arp:     map[string]string{},
		disk:    map[string]int64{},
	}
}

// record appends one call; callers hold f.mu. Args are copied so later mutation by the
// caller cannot alter the record.
func (f *FW) record(surface, name string, args ...string) {
	var at time.Time
	if f.clock != nil {
		at = f.clock.Now()
	}
	f.calls = append(f.calls, Call{Surface: surface, Name: name, Args: append([]string(nil), args...), At: at})
}

// Calls returns the ordered call record of one surface.
func (f *FW) Calls(surface string) []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []Call{}
	for _, c := range f.calls {
		if c.Surface == surface {
			out = append(out, c)
		}
	}
	return out
}

// popLast consumes the head of a queue; the final element stays and repeats.
func popLast[T any](q []T) (v T, rest []T, ok bool) {
	if len(q) == 0 {
		return v, q, false
	}
	v = q[0]
	if len(q) > 1 {
		q = q[1:]
	}
	return v, q, true
}

// popOnce consumes the head of a queue; nothing repeats.
func popOnce[T any](q []T) (v T, rest []T, ok bool) {
	if len(q) == 0 {
		return v, q, false
	}
	return q[0], q[1:], true
}

// wnetErr converts a scripted Win32 code to an error (nil for 0). The error wraps a
// syscall.Errno so winsys.ErrnoOf can recover the code; it never carries a password.
func wnetErr(op, remote string, code uint32) error {
	if code == 0 {
		return nil
	}
	return fmt.Errorf("fakewin: WNet %s %s: %w", op, remote, syscall.Errno(code))
}

// ScriptAdd queues result codes for WNet Add on remote (0 = ok, otherwise a Win32 error).
func (f *FW) ScriptAdd(remote string, codes ...uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addQ[remote] = append(f.addQ[remote], codes...)
}

// ScriptCancel queues result codes for WNet Cancel on remote.
func (f *FW) ScriptCancel(remote string, codes ...uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelQ[remote] = append(f.cancelQ[remote], codes...)
}

// Add implements the WNet connect surface (winsys.WNet). The password is never recorded.
func (f *FW) Add(remote, user, password string, explicit bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record(surfWNet, "Add", remote, user, strconv.FormatBool(explicit))
	code, rest, ok := popOnce(f.addQ[remote])
	f.addQ[remote] = rest
	if !ok {
		return nil
	}
	return wnetErr("Add", remote, code)
}

// Cancel implements the WNet cancel surface (winsys.WNet).
func (f *FW) Cancel(remote string, force bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record(surfWNet, "Cancel", remote, strconv.FormatBool(force))
	code, rest, ok := popOnce(f.cancelQ[remote])
	f.cancelQ[remote] = rest
	if !ok {
		return nil
	}
	return wnetErr("Cancel", remote, code)
}

// ScriptDial queues open/closed answers for dials to addr (for example "10.0.0.5:445").
// The last queued answer repeats once the queue is exhausted.
func (f *FW) ScriptDial(addr string, open ...bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dialQ[addr] = append(f.dialQ[addr], open...)
}

// Dial implements the port reachability surface (winsys.Ports).
func (f *FW) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record(surfPorts, "Dial", network, addr)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	open, rest, ok := popLast(f.dialQ[addr])
	f.dialQ[addr] = rest
	if ok && !open {
		return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
	}
	// Open (default or scripted): an in-memory pipe end; the peer is closed at once so
	// nothing is left blocked and no real socket is opened.
	client, peer := net.Pipe()
	_ = peer.Close()
	return client, nil
}

// ScriptTool queues results for RunSystemTool calls of one tool name. Each scripted
// result is used once; afterwards the unscripted default for that tool applies.
func (f *FW) ScriptTool(name string, results ...winsys.ToolResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.toolQ[name] = append(f.toolQ[name], results...)
}

// RunSystemTool implements the tool runner surface (winsys.RunSystemTool). Nothing is spawned.
// An unscripted "shutdown" returns exit 5 (refused); other unscripted tools return exit 0.
func (f *FW) RunSystemTool(ctx context.Context, name string, args []string, limit time.Duration) winsys.ToolResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record(surfTool, name, args...)
	res, rest, ok := popOnce(f.toolQ[name])
	f.toolQ[name] = rest
	if ok {
		return res
	}
	if name == toolShutdown {
		return winsys.ToolResult{Exit: shutdownRefus}
	}
	return winsys.ToolResult{Exit: 0}
}

// SetARP maps ip to mac for SendARP.
func (f *FW) SetARP(ip, mac string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.arp[ip] = mac
}

// SendARP returns the MAC scripted for ip (ARP lookup surface). An unknown ip is an error,
// never an invented MAC.
func (f *FW) SendARP(ip net.IP) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record(surfARP, "SendARP", ip.String())
	mac, ok := f.arp[ip.String()]
	if !ok {
		return "", errors.New("fakewin: no ARP entry for " + ip.String())
	}
	return mac, nil
}

// SetDiskFree sets the free bytes reported for path.
func (f *FW) SetDiskFree(path string, bytes int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disk[path] = bytes
}

// DiskFreeBytes returns the free bytes scripted for path (disk free surface). An unknown
// path is an error.
func (f *FW) DiskFreeBytes(path string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record(surfDiskFree, "DiskFreeBytes", path)
	n, ok := f.disk[path]
	if !ok {
		return 0, errors.New("fakewin: no disk free value for " + path)
	}
	return n, nil
}
