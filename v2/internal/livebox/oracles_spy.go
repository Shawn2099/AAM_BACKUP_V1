//go:build livebox

package livebox

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"aam/internal/core/status"
)

// NASOccurrence is one nas occurrence of a job as the harness recorded it: the NAS spies, the pass
// statuses and the job settings the shutdown rule reads (spec 12 s6.9, nas/shutdown.go).
type NASOccurrence struct {
	Job                 string   // "backup" or "weekly_audit"
	Target              string   // "nas"
	Day                 string   // YYYY-MM-DD, simulated
	PassStatuses        []string // status of each FY pass of this occurrence
	ShutdownAfterBackup bool     // shutdown_after_backup setting of the NAS
	WokeByUs            bool     // the NAS was asleep when the occurrence began, so AAM woke it
	WakeCalls           int      // wake spy calls in this occurrence
	ShutdownCalls       int      // shutdown spy calls in this occurrence
	// FoundAwake: the first Dial of the occurrence to the NAS on port 445, before any magic packet, was answered.
	FoundAwake bool
	// AfterNotGood: the previous nas backup occurrence of the lane did not have all passes good, so AAM did not
	// shut the NAS down after it.
	AfterNotGood bool
}

// NASCall is one NAS spy call and the job row whose window it fell in.
type NASCall struct {
	Op     string // "wake" or "shutdown"
	Job    string
	Target string
	Day    string
}

// LiveProcess is one entry of the process list the harness takes from the OS (GO-ORPH-01).
type LiveProcess struct {
	Image   string // image name or full path
	CmdLine string // full command line
}

// spyCommandRecord is the part of one commands.jsonl line the oracles read (runlog.AppendCommand).
type spyCommandRecord struct {
	Argv []string `json:"argv"`
}

// spyPathToken finds the filesystem paths in one argv token (the same shape as the S15 rule of the
// Python harness): a drive path or a UNC path.
var spyPathToken = regexp.MustCompile(`[A-Za-z]:\\[^\s"'*?<>|]*|\\\\[^\s"'*?<>|]+`)

// CheckNASOccurrences (GO-SPY-01 for job "backup", GO-SPY-03 for job "weekly_audit"). Per nas occurrence
// of job: one wake episode, and one shutdown only when every pass is good (status.IsGood), shutdown_after_backup is
// on and AAM woke the NAS. Otherwise no shutdown. NOT_RUN when the job has no nas occurrence.
func CheckNASOccurrences(id, job string, occ []NASOccurrence) Check {
	return checkNASOccurrences(id, job, occ, false)
}

// CheckNASOccurrencesAwakeRule is CheckNASOccurrences with one more rule (P-number in docs/DECISIONS.md): an
// occurrence that follows a non-good nas backup night (AfterNotGood) and found the NAS already answering on port 445
// (FoundAwake) must call wake 0 times and shutdown 0 times. AAM left the NAS on after the bad night, finds it awake
// and did not wake it, so it must not shut it down. Every other occurrence gets the normal judgement, so a missed
// wake after a good night is still a fault. The whole-drive lane uses it for GO-SPY-01; the FY lane does not.
func CheckNASOccurrencesAwakeRule(id, job string, occ []NASOccurrence) Check {
	return checkNASOccurrences(id, job, occ, true)
}

func checkNASOccurrences(id, job string, occ []NASOccurrence, awakeRule bool) Check {
	want := fmt.Sprintf("%s nas: wake=1 per occurrence; shutdown=1 only if all passes good (%s etc.), "+
		"shutdown_after_backup and woken by AAM, else 0", job, status.Success)
	if awakeRule {
		want += "; after a non-good night with the NAS found awake on 445: wake=0 and shutdown=0"
	}
	c := Check{ID: id, Expected: want}
	var problems []string
	n, awake := 0, 0
	for _, o := range occ {
		if o.Job != job || o.Target != "nas" {
			continue
		}
		n++
		if awakeRule && o.AfterNotGood && o.FoundAwake {
			awake++
			if o.WakeCalls != 0 || o.ShutdownCalls != 0 {
				problems = append(problems, fmt.Sprintf("%s %s: NAS found awake after a non-good night: wake called %d times, "+
					"shutdown %d times, want 0 and 0 (passes %v)", o.Day, job, o.WakeCalls, o.ShutdownCalls, o.PassStatuses))
			}
			continue
		}
		wantShutdown := 0
		if spyAllGood(job, o.PassStatuses) && o.ShutdownAfterBackup && o.WokeByUs {
			wantShutdown = 1
		}
		if o.WakeCalls != 1 {
			problems = append(problems, fmt.Sprintf("%s %s: wake called %d times, want 1", o.Day, job, o.WakeCalls))
		}
		if o.ShutdownCalls != wantShutdown {
			problems = append(problems, fmt.Sprintf("%s %s: shutdown called %d times, want %d (passes %v, shutdown_after_backup=%t, woken_by_us=%t)",
				o.Day, job, o.ShutdownCalls, wantShutdown, o.PassStatuses, o.ShutdownAfterBackup, o.WokeByUs))
		}
	}
	obs := fmt.Sprintf("%d nas %s occurrences", n, job)
	if awakeRule {
		obs += fmt.Sprintf(", %d found awake after a non-good night", awake)
	}
	c.Observed = obs
	if n == 0 {
		c.Verdict = NotRun
		return c
	}
	return spyVerdict(c, problems)
}

// AllPassesGood reports whether every pass status of a nas occurrence of job is good (the shutdown rule's
// AllPassesGood). Empty is not good.
func AllPassesGood(job string, passes []string) bool { return spyAllGood(job, passes) }

// CheckWakePerPass (GO-SPY-02): a nas backup occurrence with two FY passes still wakes the NAS once.
// NOT_RUN when no nas backup occurrence had two passes.
func CheckWakePerPass(occ []NASOccurrence) Check {
	c := Check{ID: "GO-SPY-02", Expected: "one wake episode per nas backup occurrence, also with 2 FY passes"}
	n := 0
	var problems []string
	for _, o := range occ {
		if o.Job != "backup" || o.Target != "nas" || len(o.PassStatuses) < 2 {
			continue
		}
		n++
		if o.WakeCalls != 1 {
			problems = append(problems, fmt.Sprintf("%s backup with %d passes: wake called %d times, want 1",
				o.Day, len(o.PassStatuses), o.WakeCalls))
		}
	}
	c.Observed = fmt.Sprintf("%d nas backup occurrences with two passes", n)
	if n == 0 {
		c.Verdict = NotRun
		return c
	}
	return spyVerdict(c, problems)
}

// CheckNASCallScope (GO-SPY-04): every NAS spy call falls in a nas backup or nas weekly_audit row. The
// rollover check, maintenance, the reports and the cloud rows make no NAS call.
func CheckNASCallScope(calls []NASCall) Check {
	c := Check{ID: "GO-SPY-04", Expected: "0 NAS spy calls outside nas backup and nas weekly_audit rows"}
	var problems []string
	for _, call := range calls {
		inScope := call.Target == "nas" && (call.Job == "backup" || call.Job == "weekly_audit")
		if !inScope {
			problems = append(problems, fmt.Sprintf("%s %s on job %s target %q", call.Day, call.Op, call.Job, call.Target))
		}
	}
	c.Observed = fmt.Sprintf("%d NAS spy calls", len(calls))
	return spyVerdict(c, problems)
}

// CheckNoShutdownBinary (GO-SPY-05): no commands.jsonl under runLogs names shutdown.exe in its argv. The
// real power path is RunTool(shutdown.exe) and SendUDP (Wake-on-LAN); the spies replace both (S-GO-9), so
// a real shutdown would leave an argv record. SendUDP is not logged, so only shutdown.exe is covered here.
func CheckNoShutdownBinary(runLogs string, allowedRemoteHosts ...string) Check {
	c := Check{ID: "GO-SPY-05", Expected: "no shutdown.exe in any commands.jsonl argv"}
	files, records, err := spyReadCommands(runLogs)
	if err != nil {
		return spyFail(c, fmt.Sprintf("run_logs unreadable: %v", err))
	}
	var problems []string
	for _, rec := range records {
		for i, tok := range rec.argv {
			if strings.EqualFold(spyBase(tok), "shutdown.exe") && !spyRemoteShutdown(rec.argv[i+1:], allowedRemoteHosts) {
				problems = append(problems, fmt.Sprintf("%s: %s", rec.file, strings.Join(rec.argv, " ")))
				break
			}
		}
	}
	c.Observed = fmt.Sprintf("%d commands.jsonl files, %d command records", files, len(records))
	return spyVerdict(c, problems)
}

// spyRemoteShutdown is true when the shutdown argv tail is "/m \host ..." for an allowed host. The product logs
// its shutdown argv, but the spy RunTool never executes it (S-GO-9), so a logged remote shutdown of the lane NAS
// host is expected; any other shutdown (local, or another host) is not.
func spyRemoteShutdown(tail, hosts []string) bool {
	for i := 0; i+1 < len(tail); i++ {
		if strings.EqualFold(tail[i], "/m") {
			h := strings.TrimPrefix(tail[i+1], `\`)
			for _, a := range hosts {
				if strings.EqualFold(h, a) {
					return true
				}
			}
		}
	}
	return false
}

// CheckLockAbsent (GO-LOCK-01): the backup lock file is gone after a drain. Pass lockPath = paths.Paths.Lock().
func CheckLockAbsent(lockPath string) Check {
	c := Check{ID: "GO-LOCK-01", Expected: lockPath + " absent after drain"}
	_, err := os.Stat(lockPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		c.Verdict = Pass
		c.Observed = "absent"
	case err == nil:
		c.Verdict = Fail
		c.Observed = "present"
		c.Evidence = []string{lockPath + " still exists"}
	default:
		return spyFail(c, fmt.Sprintf("lock unreadable: %v", err))
	}
	return c
}

// CheckArgvInLane (GO-ARGV-01, S15): every path token in argv[1:] of every commands.jsonl is under
// laneRoot. A UNC token is allowed only for a host in allowedUNCHosts (the lane NAS share). An aam_gcs:
// token must be aam_gcs:<laneRoot>\bucket or below it. argv[0] is the tool and is not checked. NOT_RUN
// when there are no command records at all.
func CheckArgvInLane(runLogs, laneRoot string, allowedUNCHosts []string) Check {
	c := Check{
		ID:       "GO-ARGV-01",
		Expected: fmt.Sprintf("every argv path under %s (UNC hosts %v, aam_gcs: under %s\\bucket)", laneRoot, allowedUNCHosts, laneRoot),
	}
	files, records, err := spyReadCommands(runLogs)
	if err != nil {
		return spyFail(c, fmt.Sprintf("run_logs unreadable: %v", err))
	}
	if len(records) == 0 {
		c.Verdict = NotRun
		c.Observed = fmt.Sprintf("%d commands.jsonl files, no records", files)
		return c
	}
	bucket := laneRoot + `\bucket`
	tokens := 0
	var problems []string
	for _, rec := range records {
		for _, tok := range rec.argv[min(1, len(rec.argv)):] {
			if strings.HasPrefix(tok, "aam_gcs:") {
				tokens++
				rest := tok[len("aam_gcs:"):]
				if !spyUnder(rest, bucket) {
					problems = append(problems, fmt.Sprintf("%s: remote %s outside %s", rec.file, tok, bucket))
				}
				continue
			}
			for _, p := range spyPathToken.FindAllString(tok, -1) {
				tokens++
				if strings.HasPrefix(p, `\\`) {
					if !spyUNCAllowed(p, allowedUNCHosts) {
						problems = append(problems, fmt.Sprintf("%s: UNC path %s not on an allowed host", rec.file, p))
					}
					continue
				}
				if !spyUnder(p, laneRoot) {
					problems = append(problems, fmt.Sprintf("%s: argv path %s outside %s", rec.file, p, laneRoot))
				}
			}
		}
	}
	c.Observed = fmt.Sprintf("%d commands.jsonl files, %d records, %d path tokens checked", files, len(records), tokens)
	return spyVerdict(c, problems)
}

// CheckNoOrphanRclone (GO-ORPH-01): after a drain no live rclone.exe has a command line that names the lane
// root. procs is the process list the harness read from the OS.
func CheckNoOrphanRclone(laneRoot string, procs []LiveProcess) Check {
	c := Check{ID: "GO-ORPH-01", Expected: "no live rclone.exe whose command line contains " + laneRoot}
	root := spyNormPath(laneRoot)
	var problems []string
	rclones := 0
	for _, p := range procs {
		if !strings.EqualFold(spyBase(p.Image), "rclone.exe") {
			continue
		}
		rclones++
		if spyCmdHasRoot(spyNormPath(p.CmdLine), root) {
			problems = append(problems, fmt.Sprintf("live rclone.exe under lane: %s", p.CmdLine))
		}
	}
	c.Observed = fmt.Sprintf("%d processes listed, %d rclone.exe", len(procs), rclones)
	return spyVerdict(c, problems)
}

// spyReadCommands reads every commands.jsonl under runLogs. It returns the number of files and the parsed
// records with their file name. An unreadable runLogs is an error (fail closed).
func spyReadCommands(runLogs string) (int, []spyRecordFile, error) {
	var files []string
	err := filepath.WalkDir(runLogs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == "commands.jsonl" {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	var out []spyRecordFile
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return 0, nil, err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var rec spyCommandRecord
			if err := json.Unmarshal([]byte(line), &rec); err != nil {
				return 0, nil, fmt.Errorf("%s line %d: %w", f, i+1, err)
			}
			out = append(out, spyRecordFile{file: f, argv: rec.Argv})
		}
	}
	return len(files), out, nil
}

// spyRecordFile is one parsed commands.jsonl record with the file it came from.
type spyRecordFile struct {
	file string
	argv []string
}

// spyNormPath lower-cases a path, makes its separators backslashes and cleans "." and "..".
func spyNormPath(p string) string {
	s := strings.ToLower(strings.ReplaceAll(p, `\`, "/"))
	s = path.Clean(s)
	return strings.ReplaceAll(s, "/", `\`)
}

// spyCmdHasRoot reports whether the normalised command line holds root as a whole path: root must be followed
// by the end, a backslash, a space or a quote, so C:\lane2 is not under C:\lane.
func spyCmdHasRoot(cmd, root string) bool {
	for from := 0; ; {
		i := strings.Index(cmd[from:], root)
		if i < 0 {
			return false
		}
		end := from + i + len(root)
		if end == len(cmd) || strings.ContainsRune(`\ "'`, rune(cmd[end])) {
			return true
		}
		from += i + 1
	}
}

// spyUnder reports whether p equals root or lies below it, comparing normalised paths.
func spyUnder(p, root string) bool {
	np, nr := spyNormPath(p), spyNormPath(root)
	return np == nr || strings.HasPrefix(np, nr+`\`)
}

// spyUNCAllowed reports whether a UNC path names one of the allowed hosts.
func spyUNCAllowed(p string, hosts []string) bool {
	rest := strings.TrimPrefix(p, `\\`)
	host := rest
	if i := strings.IndexByte(rest, '\\'); i >= 0 {
		host = rest[:i]
	}
	for _, h := range hosts {
		if strings.EqualFold(host, h) {
			return true
		}
	}
	return false
}

// spyBase is the last element of a Windows path or command token.
func spyBase(p string) string {
	return p[strings.LastIndexAny(p, `\/`)+1:]
}

// spyAllGood is true when there is at least one pass and every pass is a good terminal status for job.
func spyAllGood(job string, passes []string) bool {
	if len(passes) == 0 {
		return false
	}
	for _, s := range passes {
		st := status.Status(s)
		if job == "weekly_audit" {
			if st != status.Verified && st != status.PendingBackup && st != status.Success {
				return false
			}
		} else if !status.IsGood(job, st) { // spec 12 AllPassesGood
			return false
		}
	}
	return true
}

// spyVerdict sets PASS when there are no problems, FAIL with the problems as evidence otherwise.
func spyVerdict(c Check, problems []string) Check {
	if len(problems) == 0 {
		c.Verdict = Pass
		return c
	}
	c.Verdict = Fail
	c.Evidence = problems
	return c
}

// spyFail is a FAIL with one reason, used when the evidence cannot be read.
func spyFail(c Check, reason string) Check {
	c.Verdict = Fail
	c.Observed = reason
	c.Evidence = []string{reason}
	return c
}
