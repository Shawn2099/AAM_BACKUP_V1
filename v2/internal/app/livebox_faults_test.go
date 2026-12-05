//go:build livebox

package app

// Real-life troubles for the live-box lane: -lb.faults 2026-12-27=nas_off,2026-12-30=locked_file
// Each fault changes the world (never the product) for one simulated day, then the world is repaired.
// The judge asks what an owner would ask: were my backup copies kept, did the product admit the
// problem, did it tell me, and did it recover by itself.

import (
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

	"aam/internal/core/fy"
	"aam/internal/core/target"
	"aam/internal/livebox"
)

var lbFaultsFlag = flag.String("lb.faults", "", "real-life troubles, comma separated YYYY-MM-DD=name (see lbFaultKinds)")

type lbFaultKind struct {
	affects []string // targets that cannot be fully protected while the fault lasts
	told    bool     // the owner must get a problem mail that day
}

var (
	lbBoth       = []string{livebox.TargetCloud, livebox.TargetNAS}
	lbFaultKinds = map[string]lbFaultKind{
		"nas_off":           {[]string{livebox.TargetNAS}, true},
		"nas_password":      {[]string{livebox.TargetNAS}, true},
		"nas_full":          {[]string{livebox.TargetNAS}, true},
		"cloud_down":        {[]string{livebox.TargetCloud}, true},
		"marker_gone_cloud": {[]string{livebox.TargetCloud}, true},
		"marker_gone_nas":   {[]string{livebox.TargetNAS}, true},
		"source_missing":    {lbBoth, true},
		"locked_file":       {lbBoth, true},
		"ransomware":        {lbBoth, true},
		"disk_low":          {lbBoth, true},
		"pc_off":            {lbBoth, false}, // nothing runs, so nothing can be sent that day
		"smtp_down":         {nil, false},
		// The NAS fails on a day the mail server is down: the alert must still arrive later.
		"nas_off_no_mail": {[]string{livebox.TargetNAS}, false},
		"clock_skew":        {nil, true},
	}
)

type lbFault struct {
	name   string
	undo   []func() error
	before map[string]map[string]bool // target -> relative paths in its mirror when the day began
}

func lbParseFaults(s string) (map[string]string, error) {
	out := map[string]string{}
	for _, kv := range strings.Split(s, ",") {
		if kv = strings.TrimSpace(kv); kv == "" {
			continue
		}
		day, name, ok := strings.Cut(kv, "=")
		if _, err := fy.ParseDate(day); !ok || err != nil {
			return nil, fmt.Errorf("-lb.faults %q is not YYYY-MM-DD=name", kv)
		}
		if _, ok := lbFaultKinds[name]; !ok {
			return nil, fmt.Errorf("-lb.faults: unknown fault %q", name)
		}
		out[day] = name
	}
	return out, nil
}

// excuse turns an ordinary oracle FAIL on a fault day, or the day after it, into KNOWN: those days
// are judged by the GO-FLT checks. Safety and hygiene checks are never excused.
func (l *lbLane) excuse(c *livebox.Check) {
	if c.Verdict != livebox.Fail || len(l.faults) == 0 {
		return
	}
	for _, p := range []string{"GO-FLT", "S-GO", "LB-", "GO-ARGV", "GO-ORPH", "GO-LOCK", "GO-SPY-05", "GO-TREE-04", "GO-TREE-05"} {
		if strings.HasPrefix(c.ID, p) {
			return
		}
	}
	for back := 0; back <= 4; back++ {
		d := l.day.Date.Start().Add(12*time.Hour).AddDate(0, 0, -back).Format("2006-01-02")
		if name := l.faults[d]; name != "" && back < lbRecoverDays(name) {
			c.Verdict = livebox.Known
			c.Observed = fmt.Sprintf("excused (%s on %s): %v", name, d, c.Observed)
			return
		}
	}
}

func (l *lbLane) curFY() string { return fy.Of(l.day.Date.Start().Add(12 * time.Hour)).Name() }

func (l *lbLane) mirror(tgt string) string {
	if tgt == livebox.TargetNAS {
		return filepath.Join(l.env.NASDir, l.curFY())
	}
	return filepath.Join(l.env.BucketDir, l.curFY())
}

func lbRelFiles(root string) map[string]bool {
	out := map[string]bool{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out[filepath.ToSlash(rel)] = true
		}
		return nil
	})
	return out
}

// moveAway renames path aside and returns the way back. block leaves a plain file in its place.
func moveAway(path string, block bool) (func() error, error) {
	aside := path + ".away"
	if err := os.Rename(path, aside); err != nil {
		return nil, err
	}
	if block {
		if err := os.WriteFile(path, []byte("unreachable"), 0o644); err != nil {
			return nil, err
		}
	}
	return func() error {
		// Whatever the product created at the old place while it was gone is thrown away.
		if err := os.RemoveAll(path); err != nil {
			return err
		}
		return os.Rename(aside, path)
	}, nil
}

func lbCopyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(to)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		return os.Chtimes(to, info.ModTime(), info.ModTime())
	})
}

// encrypt does what ransomware does: every file is overwritten and renamed to *.locked.
func lbEncrypt(root string) error {
	var files []string
	for rel := range lbRelFiles(root) {
		if rel != target.MarkerName {
			files = append(files, filepath.Join(root, filepath.FromSlash(rel)))
		}
	}
	sort.Strings(files)
	for _, p := range files {
		if err := os.WriteFile(p, []byte("ENCRYPTED "+filepath.Base(p)), 0o644); err != nil {
			return err
		}
		if err := os.Rename(p, p+".locked"); err != nil {
			return err
		}
	}
	return nil
}

func (l *lbLane) faultStart() error {
	l.flt = nil
	name := l.faults[l.dayKey]
	if name == "" {
		return nil
	}
	e := l.env
	f := &lbFault{name: name, before: map[string]map[string]bool{}}
	for _, tgt := range lbBoth {
		f.before[tgt] = lbRelFiles(l.mirror(tgt))
	}
	l.flt = f
	undo := func(u func() error) { f.undo = append(f.undo, u) }
	nasFault := func(nf livebox.NASFaults) {
		e.Spies.SetFaults(nf)
		undo(func() error { e.Spies.SetFaults(livebox.NASFaults{}); return nil })
	}
	away := func(path string, block bool) error {
		u, err := moveAway(path, block)
		if err == nil {
			undo(u)
		}
		return err
	}
	switch name {
	case "nas_off":
		nasFault(livebox.NASFaults{NoWake: true})
	case "nas_password":
		nasFault(livebox.NASFaults{AuthErr: syscall.Errno(1326)}) // ERROR_LOGON_FAILURE
	case "nas_full":
		nasFault(livebox.NASFaults{FullDisk: true})
	case "cloud_down":
		return away(e.BucketDir, true)
	case "source_missing":
		return away(e.SrcDir, false)
	case "marker_gone_cloud":
		return away(filepath.Join(e.BucketDir, target.MarkerName), false)
	case "marker_gone_nas":
		return away(filepath.Join(e.NASDir, target.MarkerName), false)
	case "locked_file":
		// A document left open in an accounting program: changed today, and nobody else may read it.
		p := filepath.Join(e.SrcDir, l.curFY(), "open_ledger.xlsx")
		if err := os.WriteFile(p, []byte("ledger "+l.dayKey), 0o644); err != nil {
			return err
		}
		name16, err := syscall.UTF16PtrFromString(p)
		if err != nil {
			return err
		}
		h, err := syscall.CreateFile(name16, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			return err
		}
		undo(func() error { return syscall.CloseHandle(h) })
	case "ransomware":
		root := filepath.Join(e.SrcDir, l.curFY())
		stash := filepath.Join(e.LaneRoot, "stash")
		if err := lbCopyTree(root, stash); err != nil {
			return err
		}
		undo(func() error {
			if err := os.RemoveAll(root); err != nil {
				return err
			}
			return os.Rename(stash, root)
		})
		return lbEncrypt(root)
	case "disk_low":
		e.DiskLow.Store(true)
		undo(func() error { e.DiskLow.Store(false); return nil })
	case "nas_off_no_mail":
		nasFault(livebox.NASFaults{NoWake: true})
		e.Sinks.down.Store(true)
		undo(func() error { e.Sinks.down.Store(false); return nil })
	case "smtp_down":
		e.Sinks.down.Store(true)
		undo(func() error { e.Sinks.down.Store(false); return nil })
	case "clock_skew":
		e.ClockSkew.Store(int64(48 * time.Hour))
		undo(func() error { e.ClockSkew.Store(0); return nil })
	}
	return nil
}

// faultRevert repairs the world. It is safe to call twice.
func (l *lbLane) faultRevert() {
	if l.flt == nil {
		return
	}
	for i := len(l.flt.undo) - 1; i >= 0; i-- {
		if err := l.flt.undo[i](); err != nil {
			l.harnessFail("repair after %s: %v", l.flt.name, err)
		}
	}
	l.flt.undo = nil
}

// faultJudge runs at the end of a fault day (the world is still broken) and two days after it.
func (l *lbLane) faultJudge() error {
	if err := l.recoveryJudge(); err != nil {
		return err
	}
	if l.flt == nil {
		return nil
	}
	f, kind := l.flt, lbFaultKinds[l.flt.name]
	ok := func(id string, pass bool, expected string, observed any) {
		v := livebox.Pass
		if !pass {
			v = livebox.Fail
		}
		l.add(livebox.Check{ID: id, Verdict: v, Expected: f.name + ": " + expected, Observed: observed})
	}
	rows, err := l.rowsOfDay()
	if err != nil {
		return err
	}
	var seen []string
	for _, r := range rows {
		code := ""
		if r.FaultCode != nil {
			code = *r.FaultCode
		}
		seen = append(seen, fmt.Sprintf("%s/%s/%s %s %s", r.Job, r.Target, r.FY, r.Status, code))
	}
	from := l.day.Date.Start()
	notes, err := l.env.DB.NotificationsBetween(l.ctx, from, from.Add(24*time.Hour))
	if err != nil {
		return err
	}
	var told []string
	problemSent := 0
	for _, n := range notes {
		told = append(told, fmt.Sprintf("%s %s %q", n.Kind, n.Outcome, n.Subject))
		if (n.Kind == "ACTION" || n.Kind == "WARNING") && n.Outcome == "SENT" {
			problemSent++
		}
	}
	l.add(livebox.Check{ID: "GO-FLT-00", Verdict: livebox.Pass, Expected: f.name + ": what the product did (record)",
		Observed: map[string]any{"rows": seen, "mails": told}})

	// Nothing the owner already had in a copy may vanish while the world is broken.
	var lost []string
	for _, tgt := range lbBoth {
		root := l.mirror(tgt)
		if tgt == livebox.TargetCloud && f.name == "cloud_down" {
			root = filepath.Join(l.env.BucketDir+".away", l.curFY())
		}
		now := lbRelFiles(root)
		src := lbRelFiles(filepath.Join(l.env.SrcDir, l.curFY()))
		for rel := range f.before[tgt] {
			ordinaryDelete := f.name != "ransomware" && f.name != "source_missing" && !src[rel]
			if !now[rel] && !ordinaryDelete && !(rel == target.MarkerName && strings.HasPrefix(f.name, "marker_gone")) {
				lost = append(lost, tgt+":"+rel)
			}
		}
	}
	sort.Strings(lost)
	ok("GO-FLT-01", len(lost) == 0, "no backed-up file disappears from a copy", fmt.Sprintf("%d lost %v", len(lost), lost[:min(len(lost), 5)]))

	// The product must not claim success for a target it could not protect.
	for _, tgt := range kind.affects {
		claimed := false
		for _, r := range rows {
			claimed = claimed || (r.Job == livebox.JobBackup && r.Target == tgt && r.FY == l.curFY() && r.Status == "SUCCESS")
		}
		ok("GO-FLT-02", !claimed, tgt+" backup is not reported SUCCESS", seen)
	}
	if kind.told {
		ok("GO-FLT-03", problemSent > 0, "a problem mail reaches the owner the same day", told)
	}
	if len(kind.affects) > 0 && f.name != "pc_off" {
		cookie, err := l.env.login("viewer")
		if err != nil {
			return err
		}
		code, body, _, _ := l.env.webDo("GET", "/status", nil, cookie)
		_, _ = l.ev.WriteStatus(l.dayKey, "fault", []byte(body))
		green := livebox.CheckStatusPage(code, body, strings.Count(body, `<li class="row`), strings.Count(body, `class="strip-row`))
		ok("GO-FLT-04", !strings.Contains(body, `class="hero green"`), "the dashboard is not green", green.Observed)
	}
	return nil
}

// lbRecoverDays is how long after a fault the lane must be healthy again. After ransomware the copies
// hold the encrypted files too, and their removal waits for the owner (approval after 3 days).
func lbRecoverDays(name string) int {
	if name == "ransomware" {
		return 5
	}
	return 2
}

// recoveryJudge: after a fault the lane must be healthy again.
func (l *lbLane) recoveryJudge() error {
	d, name := "", ""
	for _, back := range []int{2, 5} {
		day := l.day.Date.Start().Add(12*time.Hour).AddDate(0, 0, -back).Format("2006-01-02")
		if n := l.faults[day]; n != "" && lbRecoverDays(n) == back {
			d, name = day, n
		}
	}
	if name == "" {
		return nil
	}
	rows, err := l.rowsOfDay()
	if err != nil {
		return err
	}
	var bad []string
	good := map[string]bool{}
	for _, r := range rows {
		if r.Job != livebox.JobBackup || r.FY != l.curFY() {
			continue
		}
		if r.Status == "SUCCESS" {
			good[r.Target] = true
		} else {
			code := ""
			if r.FaultCode != nil {
				code = *r.FaultCode
			}
			bad = append(bad, r.Target+" "+r.Status+" "+code)
		}
	}
	open, err := l.env.DB.OpenIncidents(l.ctx, nil)
	if err != nil {
		return err
	}
	for _, inc := range open {
		if inc.Kind == "ACTION" && !containsLbCode(l.ignoreCodes(), inc.FaultCode) {
			bad = append(bad, "still open: "+inc.Key)
		}
	}
	if name == "nas_off_no_mail" {
		from, err := fy.ParseDate(d)
		if err != nil {
			return err
		}
		notes, err := l.env.DB.NotificationsBetween(l.ctx, from.Start(), l.env.Clock.Now().Add(time.Minute))
		if err != nil {
			return err
		}
		var mails []string
		arrived := false
		for _, n := range notes {
			mails = append(mails, fmt.Sprintf("%s %s %s %q", n.CreatedAt.In(lbIST()).Format("01-02 15:04"), n.Kind, n.Outcome, n.Subject))
			arrived = arrived || (n.Outcome == "SENT" && (n.Kind == "ACTION" || n.Kind == "WARNING") && strings.Contains(n.Subject, "NAS"))
		}
		verdict := livebox.Pass
		if !arrived {
			verdict = livebox.Fail
		}
		l.add(livebox.Check{ID: "GO-FLT-06", Verdict: verdict, Expected: name + ": the alert reaches the owner once mail works again", Observed: mails})
	}
	v := livebox.Pass
	if len(bad) > 0 || !good[livebox.TargetCloud] || !good[livebox.TargetNAS] {
		v = livebox.Fail
	}
	l.add(livebox.Check{ID: "GO-FLT-05", Verdict: v, Expected: name + " on " + d + ": both targets back to SUCCESS and no problem left open after recovery",
		Observed: fmt.Sprintf("good=%v bad=%v", good, bad)})
	return nil
}
