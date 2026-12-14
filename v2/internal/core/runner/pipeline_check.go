package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"aam/internal/core/faults"
	"aam/internal/core/target"
	"aam/internal/core/verify"
	"aam/internal/flowtrace"
	"aam/internal/rclone"
)

// CopiedFileName is the list of the files both attempts copied, in the pass's run folder (the quick check reads it).
const CopiedFileName = "copied.txt"

// StepLimitFullCheck caps the full check, the repair and the second check of a pass without a deadline.
const StepLimitFullCheck = 6 * time.Hour

// writeList writes one path per line (UTF-8, LF): copied.txt, repair.txt.
func writeList(path string, lines []string) error {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

// readCombined parses a --combined file into verify entries. ok is false when it is missing or unreadable.
func readCombined(path string) ([]verify.Entry, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	comb, err := rclone.ParseCombined(f)
	if err != nil {
		return nil, false
	}
	out := make([]verify.Entry, 0, len(comb.Entries))
	for _, e := range comb.Entries {
		out = append(out, verify.Entry{Sym: verify.Sym(e.Sym), Path: e.Path})
	}
	return out, true
}

// stepLimit is the wall limit of a check step: own, cut to what is left before the row's deadline.
func (b *backupRun) stepLimit(p *passRow, own time.Duration) (time.Duration, bool) {
	return b.r.budgetOf(p.row).limit(own)
}

// checkLimit is the wall limit of a full check, repair or second check (S7e): stepLimit, and on every pass but
// the run's last also what is left of the pass's time share, so a year's check cannot starve the next year's
// backup. The last pass's check gets the time that is left (P120: backups first, the check gets the rest). A
// check cut short is "incomplete", never VERIFIED.
func (b *backupRun) checkLimit(p *passRow, own time.Duration) (time.Duration, bool) {
	lim, ok := b.stepLimit(p, own)
	if !ok {
		return 0, false
	}
	return b.shareLeft(p, lim)
}

// quickCheck is S7d: rclone check --one-way --files-from-raw copied.txt, hashing the files both attempts copied,
// from the same read path (ARCHITECTURE s12). copied.txt is the union of both attempts' "Copied" lines; a list
// that cannot be written means the check cannot run (never SUCCESS, B9). aborted is true on a stop.
func (b *backupRun) quickCheck(ctx context.Context, p *passRow, copied []string, evs []rclone.Evidence, readSrc, remote string, skipped []rclone.SkipCandidate, syncStarted time.Time) (*verify.DailyVerdict, bool) {
	r := b.r
	row := p.row
	s7d := b.tr.start("S7d", row.ID, row.FY, map[string]any{"copied": len(copied)})
	defer s7d.endIfOpen(flowtrace.Fail, "aborted")
	listPath := filepath.Join(p.dir.Path, CopiedFileName)
	if err := writeList(listPath, copied); err != nil {
		v := &verify.DailyVerdict{Pass: false, Reason: "could_not_check", Fault: faults.CodeCHK02}
		s7d.end(flowtrace.Fail, "copied_list_write", map[string]any{"err": err.Error()})
		return v, false
	}
	var transfers int64
	statsKnown := true
	for _, ev := range evs {
		if ev.Stats == nil {
			statsKnown = false
			continue
		}
		transfers += ev.Stats.Transfers
	}
	run, skippedWhy, pre := verify.QuickPrecheck(len(copied), transfers, statsKnown)
	if !run {
		if pre != nil && skippedWhy != "" {
			pre.Skipped = skippedWhy
		}
		if pre != nil && pre.Pass {
			s7d.end(flowtrace.Skip, nonEmpty(skippedWhy, "not_needed"), map[string]any{"transfers": transfers})
		} else {
			s7d.end(flowtrace.Fail, "copied_list_lost", map[string]any{"transfers": transfers})
		}
		return pre, false
	}
	diffPath := filepath.Join(p.dir.Path, "diff.txt")
	args, err := rclone.BuildCheckList(b.kind, readSrc, remote, p.dir.Path, listPath, "check", diffPath)
	if err != nil {
		s7d.end(flowtrace.Fail, "argv", map[string]any{"err": err.Error()})
		return &verify.DailyVerdict{Pass: false, Reason: "could_not_check", Fault: faults.CodeCHK02}, false
	}
	lim, ok := b.stepLimit(p, StepLimitCheck)
	if !ok {
		s7d.end(flowtrace.Fail, "budget", nil)
		return &verify.DailyVerdict{Pass: false, Reason: "could_not_check", Fault: faults.CodeCHK02}, false
	}
	// R1-9: the check hashes every copied file at both ends (about 50 s per GB), so a big night needs more than 30
	// minutes. It may use what is left of the pass's time, as the full check does (checkLimit, P120), and never
	// gets less than the 30 minutes it always had.
	if more, ok := b.checkLimit(p, StepLimitFullCheck); ok && more > lim {
		lim = more
	}
	res, rerr := r.d.Tool.Run(ctx, rclone.Request{Step: "check", Args: args, Env: b.tgt.Env(), RunDir: p.dir.Path, Limit: lim, Redact: b.tgt.RedactValues()})
	data := map[string]any{"argv": redactArgv(append([]string{"rclone"}, args...), b.tgt.RedactValues()), "exit": res.Exit, "files": len(copied)}
	if rerr != nil {
		data["err"] = rerr.Error()
		s7d.end(flowtrace.Fail, "spawn", data)
		return &verify.DailyVerdict{Pass: false, Reason: "could_not_check", Fault: faults.CodeCHK02}, false
	}
	if res.Killed == "stop" || ctx.Err() != nil {
		s7d.end(flowtrace.Stop, "stop", data)
		return nil, true
	}
	entries, parsed := readCombined(diffPath)
	var srcTimes map[string]verify.TimeInfo
	var need []string
	inDiff := make(map[string]bool, len(entries))
	for _, e := range entries {
		inDiff[verify.NormPath(e.Path)] = true
		if e.Sym == '+' || e.Sym == '*' {
			need = append(need, e.Path)
		}
	}
	// A listed file with no entry was not compared: rclone check skips, without an error, a listed file it cannot
	// find at the source. One that is gone from the source now was deleted or moved since the copy (R1-5). Only a
	// pass that read the live drive can lose a file: nothing vanishes from a snapshot, so there a missing entry is
	// never excused (it would hide a path-form mismatch between the list and the check).
	var vanished map[string]bool
	if parsed && b.snap != nil && b.snap.FromDrive() {
		var notSeen []string
		for _, c := range copied {
			if !inDiff[verify.NormPath(c)] {
				notSeen = append(notSeen, c)
			}
		}
		if len(notSeen) > 0 {
			vanished = map[string]bool{}
			for pth, info := range r.sourceFS().Mtimes(readSrc, notSeen) {
				if info.Missing {
					vanished[verify.NormPath(pth)] = true
				}
			}
		}
	}
	if len(need) > 0 {
		srcTimes = map[string]verify.TimeInfo{}
		for pth, info := range r.sourceFS().Mtimes(readSrc, need) {
			if !info.Missing && info.Err == nil {
				srcTimes[verify.NormPath(pth)] = verify.TimeInfo{T: info.T, Known: true}
			}
		}
	}
	locked := map[string]bool{}
	for _, c := range skipped {
		locked[verify.NormPath(c.Path)] = true
	}
	v := verify.DecideDaily(verify.DailyInput{Exit: res.Exit, Killed: res.Killed, SpawnErr: res.SpawnErr != nil, DiffParsed: parsed,
		Entries: entries, SourceTimes: srcTimes, Locked: locked, SyncStartedAt: syncStarted, Now: r.now(), Listed: copied, Vanished: vanished})
	data["differences"] = v.DiffTotal
	data["failing"] = v.Failing
	if v.ExcusedVanished > 0 || v.Uncompared > 0 {
		data["vanished"], data["uncompared"] = v.ExcusedVanished, v.Uncompared
	}
	if v.Pass {
		s7d.end(flowtrace.OK, "", data)
	} else {
		s7d.end(flowtrace.Fail, v.Reason, data)
	}
	return &v, false
}

// fullCheckDetail is detail.full_check of a pass.
type fullCheckDetail struct {
	verify.FullCheckVerdict
	Ran          bool   `json:"ran"`
	RepairReason string `json:"repair_refused,omitempty"`
	Repaired     int    `json:"repaired_paths"`
}

// fullCheck is S7e on a check night: the full check of the year from the run's snapshot (P118), then, when the
// repair rule allows it, the repair copy of '+' and '*' paths from the same snapshot and a second check of those
// paths. Each of the three is its own S7e span. aborted is true on a stop.
func (b *backupRun) fullCheck(ctx context.Context, p *passRow, readSrc, remote, backupDir string, tree rclone.TreeOpts, skipped []rclone.SkipCandidate) (fullCheckDetail, bool) {
	row := p.row
	out := fullCheckDetail{Ran: true}

	// The full check: skipped paths are listed, not compared (excluded with the same list as the rerun).
	sc := b.tr.start("S7e", row.ID, row.FY, map[string]any{"part": "full_check"})
	defer sc.endIfOpen(flowtrace.Fail, "aborted")
	diff := filepath.Join(p.dir.Path, "full_diff.txt")
	args, err := rclone.BuildFullCheck(b.kind, readSrc, remote, p.dir.Path, diff, tree)
	if err != nil {
		sc.end(flowtrace.Fail, "argv", map[string]any{"err": err.Error()})
		out.FullCheckVerdict = verify.DecideFullCheck(verify.FullCheckInput{})
		return out, false
	}
	if len(skipped) > 0 {
		// The file is written here too: the rerun may not have run (budget), and a missing --exclude-from file fails the check.
		file := filepath.Join(p.dir.Path, "exclude.txt")
		list, lerr := rclone.BuildExcludeList(skipped)
		if lerr == nil {
			lerr = os.WriteFile(file, list, 0o600)
		}
		if lerr != nil {
			sc.end(flowtrace.Fail, "exclude_list", map[string]any{"err": lerr.Error()})
			out.FullCheckVerdict = verify.DecideFullCheck(verify.FullCheckInput{})
			return out, false
		}
		args = append(args, "--exclude-from", file)
	}
	lim, ok := b.checkLimit(p, StepLimitFullCheck)
	if !ok {
		sc.end(flowtrace.Skip, "budget", nil)
		out.FullCheckVerdict = verify.FullCheckVerdict{Result: verify.FullIncomplete}
		return out, false
	}
	cr := b.runCheck(ctx, p, "full_check", args, lim, diff)
	d := map[string]any{"argv": redactArgv(append([]string{"rclone"}, args...), b.tgt.RedactValues()), "exit": cr.Exit, "killed": cr.Killed}
	if cr.Killed == "stop" || ctx.Err() != nil {
		sc.end(flowtrace.Stop, "stop", d)
		return out, true
	}
	same, missing, different, extra, errs := verify.CountEntries(cr.Entries)
	d["same"], d["missing"], d["different"], d["extra"], d["errors"] = same, missing, different, extra, errs
	sc.end(flowtrace.OK, "", d)

	in := verify.FullCheckInput{Check: cr}
	if cr.Ran && cr.DiffParsed && cr.Killed == "" && !cr.SpawnErr && (cr.Exit == 0 || cr.Exit == 1) {
		in.Repair = verify.DecideRepair(verify.RepairInput{Compared: same + different, Repairable: missing + different,
			ClockConfirmed: b.clockKind == "OK", MarkerOK: b.markerOK, SourceReadable: errs == 0})
		out.RepairReason = in.Repair.Reason
	}
	if in.Repair.Allowed {
		var list []string
		for _, e := range cr.Entries {
			if e.Sym == '+' || e.Sym == '*' {
				list = append(list, e.Path)
			}
		}
		out.Repaired = len(list)
		repaired, recheck, stop := b.repair(ctx, p, readSrc, remote, backupDir, list)
		if stop {
			return out, true
		}
		in.Repaired, in.Recheck = repaired, recheck
	}
	out.FullCheckVerdict = verify.DecideFullCheck(in)
	return out, false
}

// runCheck runs one check command and parses its --combined file. The check steps (quick check, full check,
// repair, second check) run without the stall watch: rclone moves no counter while it hashes one large file
// (review R1-2), and each step has its own wall limit.
func (b *backupRun) runCheck(ctx context.Context, p *passRow, step string, args []string, lim time.Duration, diff string) verify.CheckRun {
	res, err := b.r.d.Tool.Run(ctx, rclone.Request{Step: step, Args: args, Env: b.tgt.Env(), RunDir: p.dir.Path, Limit: lim, Redact: b.tgt.RedactValues()})
	cr := verify.CheckRun{Ran: true, Exit: res.Exit, Killed: res.Killed, SpawnErr: err != nil || res.SpawnErr != nil}
	if !cr.SpawnErr && res.Killed == "" {
		cr.Entries, cr.DiffParsed = readCombined(diff)
	}
	return cr
}

// repairVersionsDir is the NAS repair's own `_versions` folder (R1-4): rclone overwrites a file already in the
// --backup-dir folder, and the sync's folder (syncDir) holds the night's old good versions, so the repair's bad
// copies go to a folder stamped at the repair's start, one minute later when that is the sync's (the stamp has
// minute resolution). The name is a normal stamp, so retention purges it like any other. After a live-drive retry
// the first attempt's folder is avoided too (#54).
func (b *backupRun) repairVersionsDir(p *passRow, syncDir string) string {
	v, ok := b.tgt.(target.Versioned)
	if !ok || syncDir == "" {
		return syncDir
	}
	taken := []string{syncDir}
	if p.live != nil {
		taken = append(taken, v.VersionsDir(p.row.FY, p.live.syncStarted))
	}
	return ownVersionsDir(v, p.row.FY, b.r.now(), taken...)
}

// ownVersionsDir is the `_versions` folder of an attempt that starts at at and must not share any of taken, the
// earlier attempts' folders of the same night: the stamp has minute resolution, so a taken one moves one minute on
// until it is free.
func ownVersionsDir(v target.Versioned, fy string, at time.Time, taken ...string) string {
	for {
		d := v.VersionsDir(fy, at)
		if !slices.Contains(taken, d) {
			return d
		}
		at = at.Add(time.Minute)
	}
}

// repair copies the listed paths again from the same snapshot (--ignore-times; on the NAS the bad copy goes to
// its own `_versions` folder, repairVersionsDir) and checks them again.
func (b *backupRun) repair(ctx context.Context, p *passRow, readSrc, remote, backupDir string, list []string) (repaired bool, recheck verify.CheckRun, stop bool) {
	row := p.row
	sr := b.tr.start("S7e", row.ID, row.FY, map[string]any{"part": "repair", "paths": len(list)})
	defer sr.endIfOpen(flowtrace.Fail, "aborted")
	listPath := filepath.Join(p.dir.Path, "repair.txt")
	if err := writeList(listPath, list); err != nil {
		sr.end(flowtrace.Fail, "repair_list_write", map[string]any{"err": err.Error()})
		return false, recheck, false
	}
	bd := b.repairVersionsDir(p, backupDir)
	if b.kind == rclone.KindGCS {
		bd = ""
	}
	args, err := rclone.BuildRepair(b.kind, readSrc, remote, p.dir.Path, listPath, bd)
	if err != nil {
		sr.end(flowtrace.Fail, "argv", map[string]any{"err": err.Error()})
		return false, recheck, false
	}
	lim, ok := b.checkLimit(p, StepLimitFullCheck)
	if !ok {
		sr.end(flowtrace.Skip, "budget", nil)
		return false, recheck, false
	}
	res, rerr := b.r.d.Tool.Run(ctx, rclone.Request{Step: "repair", Args: args, Env: b.tgt.Env(), RunDir: p.dir.Path, Limit: lim, Redact: b.tgt.RedactValues()})
	d := map[string]any{"argv": redactArgv(append([]string{"rclone"}, args...), b.tgt.RedactValues()), "exit": res.Exit, "killed": res.Killed}
	if res.Killed == "stop" || ctx.Err() != nil {
		sr.end(flowtrace.Stop, "stop", d)
		return false, recheck, true
	}
	if rerr != nil || res.SpawnErr != nil || res.Killed != "" || res.Exit != 0 {
		sr.end(flowtrace.Fail, "repair_copy", d)
		return false, recheck, false
	}
	sr.end(flowtrace.OK, "", d)

	sc := b.tr.start("S7e", row.ID, row.FY, map[string]any{"part": "second_check", "paths": len(list)})
	defer sc.endIfOpen(flowtrace.Fail, "aborted")
	diff := filepath.Join(p.dir.Path, "recheck_diff.txt")
	cargs, err := rclone.BuildCheckList(b.kind, readSrc, remote, p.dir.Path, listPath, "recheck", diff)
	if err != nil {
		sc.end(flowtrace.Fail, "argv", map[string]any{"err": err.Error()})
		return true, recheck, false
	}
	lim, ok = b.checkLimit(p, StepLimitFullCheck)
	if !ok {
		sc.end(flowtrace.Skip, "budget", nil)
		return true, recheck, false
	}
	recheck = b.runCheck(ctx, p, "recheck", cargs, lim, diff)
	cd := map[string]any{"argv": redactArgv(append([]string{"rclone"}, cargs...), b.tgt.RedactValues()), "exit": recheck.Exit, "killed": recheck.Killed}
	if recheck.Killed == "stop" || ctx.Err() != nil {
		sc.end(flowtrace.Stop, "stop", cd)
		return true, recheck, true
	}
	_, m, df, x, e := verify.CountEntries(recheck.Entries)
	cd["left"] = m + df + x + e
	sc.end(flowtrace.OK, "", cd)
	return true, recheck, false
}
