package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"aam/internal/applog"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/guard"
	"aam/internal/core/schedule"
	"aam/internal/core/status"
	"aam/internal/core/target"
	"aam/internal/core/verify"
	"aam/internal/flowtrace"
	"aam/internal/rclone"
	"aam/internal/source"
	"aam/internal/store"
)

func asFault(err error, fe **target.FaultError) bool { return errors.As(err, fe) }

// passSource is the source folder of a pass under root: root\<the year's folder> in year mode (as resolved by
// fy.PlanPass, planYearFolder), root itself in whole mode. root is never cleaned (a snapshot or volume root keeps
// its form).
func (b *backupRun) passSource(root string, plan *fy.PassPlan) string {
	if b.cfg.Source.Mode == "fy" && plan != nil {
		return source.JoinRel(root, plan.Folder.Source)
	}
	return root
}

// passRemote is the destination folder of a pass: the year's remembered or own folder name (P117, FY-3).
func passRemote(tgt target.Target, row store.Run, plan *fy.PassPlan) string {
	p := target.Pass{FY: row.FY, PassOrder: row.PassOrder}
	if plan != nil {
		p.Folder = plan.Folder.Dest
	}
	return tgt.Remote(p)
}

// attempt is one rclone sync attempt with its log evidence.
type attempt struct {
	res    rclone.Result
	ev     rclone.Evidence
	evErr  string // why the log could not be read; "" when it was read
	ar     rclone.AttemptResult
	argv   []string
	runErr error
}

func (b *backupRun) runSync(ctx context.Context, p *passRow, step string, args []string, hard time.Time, srcRoot string) attempt {
	r := b.r
	res, err := r.d.Tool.Run(ctx, rclone.Request{
		Step:          step,
		Args:          args,
		Env:           b.tgt.Env(),
		RunDir:        p.dir.Path,
		StallWatch:    true,
		NoOutputLimit: time.Duration(b.cfg.Rclone.NoOutputMinutes) * time.Minute,
		HardDeadline:  hard,
		Redact:        b.tgt.RedactValues(),
	})
	a := attempt{res: res, runErr: err, argv: redactArgv(append([]string{"rclone"}, args...), b.tgt.RedactValues())}
	if err != nil && res.SpawnErr == nil {
		a.res.SpawnErr = err
	}
	a.ev, a.evErr = readEvidence(rclone.LogPath(p.dir.Path, step))
	a.ev.SourceRoot = srcRoot
	a.ar = rclone.AttemptResult{Exit: a.res.Exit, Killed: a.res.Killed, SpawnErr: a.res.SpawnErr, Evidence: a.ev}
	return a
}

// readEvidence parses one attempt's JSON log. A log that cannot be read gives empty evidence (no stats), which
// ClassifyPass never takes for SUCCESS: a missing measurement is a failure, not "fine".
func readEvidence(path string) (rclone.Evidence, string) {
	f, err := os.Open(path)
	if err != nil {
		return rclone.Evidence{}, "log_unreadable: " + err.Error()
	}
	defer f.Close()
	ev, err := rclone.ParseRunEvidence(f)
	if err != nil {
		return rclone.Evidence{}, "log_read: " + err.Error()
	}
	return ev, ""
}

func attemptData(a attempt) map[string]any {
	d := map[string]any{"argv": a.argv, "exit": a.res.Exit}
	if a.res.Killed != "" {
		d["killed"] = a.res.Killed
	}
	if a.res.SpawnErr != nil {
		d["spawn_error"] = a.res.SpawnErr.Error()
	}
	if a.evErr != "" {
		d["evidence"] = a.evErr
	}
	if st := a.ev.Stats; st != nil {
		d["stats"] = map[string]any{"transfers": st.Transfers, "bytes": st.Bytes, "deletes": st.Deletes, "errors": st.Errors, "checks": st.Checks}
	}
	d["error_lines"] = a.ev.ErrorLineCount()
	d["copied"] = len(a.ev.Copied)
	return d
}

func attemptOutcome(a attempt) (string, string) {
	switch {
	case a.res.SpawnErr != nil:
		return flowtrace.Fail, "spawn"
	case a.res.Killed == "stop":
		return flowtrace.Stop, "stop"
	case a.res.Killed != "":
		return flowtrace.Fail, "killed_" + a.res.Killed
	case a.res.Exit == 10:
		return flowtrace.Stop, "time_limit"
	case a.res.Exit != 0:
		return flowtrace.Fail, "exit_" + itoa(a.res.Exit)
	}
	return flowtrace.OK, ""
}

func itoa(n int) string { return strconv.Itoa(n) }

// serialStep is the source volume serial check (P119, P147): report only, never a block. It runs once per run.
func (b *backupRun) serialStep(ctx context.Context) map[string]any {
	if b.serial != nil {
		return b.serial
	}
	cur := b.snap.Serial()
	rec, have, err := b.r.d.Store.SourceVolumeSerial(ctx)
	d := map[string]any{"current": cur, "recorded": rec}
	if err != nil {
		// The recorded value cannot be read: report it; the serial never blocks.
		d["verdict"] = guard.SerialUnknown
		d["err"] = err.Error()
		b.serial = d
		return d
	}
	v := guard.SourceSerial(rec, have, cur)
	d["verdict"] = v
	switch v {
	case guard.SerialFirst:
		if werr := b.r.d.Store.SetSourceVolumeSerial(ctx, cur); werr != nil {
			d["record_error"] = werr.Error()
		} else {
			d["recorded_now"] = true
		}
	case guard.SerialChanged:
		b.log.Warn("source volume serial changed; the run goes on (P147)", "recorded", rec, "current", cur)
	}
	b.serial = d
	b.mergeAll(ctx, map[string]any{"source_volume": d}, 0)
	return d
}

// testWriteResult is the destination test write of the run (ARCHITECTURE s4 step 3, P149).
type testWriteResult struct {
	fault string
	where string
	data  map[string]any
	stop  bool
}

// testWrite writes and deletes a small file at NAS main and NAS `_versions`, or in the bucket, once per run,
// after the marker guard passed and before anything is moved. A failed write ends the pass FAILED with a named
// cause. It runs after the marker guard (not in S5) because a destination without this install's marker is not
// written to (SAFE-2).
func (b *backupRun) testWrite(ctx context.Context, p *passRow) *testWriteResult {
	if b.tw != nil {
		return b.tw
	}
	res := &testWriteResult{data: map[string]any{}}
	b.tw = res
	local := filepath.Join(p.dir.Path, "test_write.txt")
	if err := os.WriteFile(local, []byte("AAM Backup test write\n"), 0o600); err != nil {
		res.fault, res.where = faults.CodeSYS13, "local"
		res.data["err"] = err.Error()
		return res
	}
	var rnd [6]byte
	_, _ = rand.Read(rnd[:])
	name := ".aam_write_test_" + hex.EncodeToString(rnd[:])
	type dest struct{ where, path string }
	var dests []dest
	if b.kind == rclone.KindGCS {
		dests = append(dests, dest{"bucket", strings.TrimRight(b.tgt.Root(), "/") + "/" + name})
	} else {
		dests = append(dests, dest{"main", strings.TrimRight(b.tgt.Root(), `\`) + `\` + name})
		if v, ok := b.tgt.(target.Versioned); ok {
			vd := v.VersionsDir(p.row.FY, b.r.now())
			if i := strings.LastIndex(vd, `\`); i > 0 {
				dests = append(dests, dest{"versions", vd[:i] + `\` + name})
			}
		}
	}
	bud := b.r.budgetOf(p.row)
	for _, d := range dests {
		lim, ok := bud.limit(rclone.StepLimitProbe)
		if !ok {
			res.fault, res.where = faults.CodeRUN03, d.where
			return res
		}
		args, err := rclone.BuildProbeObjectWrite(b.kind, local, d.path, p.dir.Path)
		if err != nil {
			res.fault, res.where = faults.CodeSYS13, d.where
			return res
		}
		out, rerr := b.r.d.Tool.Run(ctx, rclone.Request{Step: "probe_object", Args: args, Env: b.tgt.Env(), RunDir: p.dir.Path, Limit: lim, Redact: b.tgt.RedactValues()})
		if rerr != nil {
			res.fault, res.where = faults.CodeSYS13, d.where
			res.data[d.where] = rerr.Error()
			return res
		}
		if out.SpawnErr != nil || out.Killed != "" || out.Exit != 0 {
			code, _, aband := measureFailure(b.kind, out, faults.CodeDST12)
			if aband {
				res.stop = true
				return res
			}
			res.fault, res.where = code, d.where
			res.data[d.where] = map[string]any{"exit": out.Exit, "killed": out.Killed}
			return res
		}
		res.data[d.where] = "written"
		dargs, err := rclone.BuildProbeObjectDelete(b.kind, d.path, p.dir.Path)
		if err == nil {
			del, derr := b.r.d.Tool.Run(ctx, rclone.Request{Step: "probe_object_delete", Args: dargs, Env: b.tgt.Env(), RunDir: p.dir.Path, Limit: lim, Redact: b.tgt.RedactValues()})
			if derr != nil || del.SpawnErr != nil || del.Killed != "" || del.Exit != 0 {
				// The test file sits beside the year folders, never inside one; it is reported, not fatal.
				res.data[d.where] = "written, not deleted"
				b.log.Warn("test write file not deleted", "where", d.where)
			} else {
				res.data[d.where] = "written and deleted"
			}
		}
	}
	return res
}

// runPass is S6 and S7 of one year.
func (b *backupRun) runPass(ctx context.Context, p *passRow) {
	r := b.r
	row := p.row
	now := r.now()
	if row.DeadlineAt != nil && headBudgetGone(row, now) {
		b.finishPass(ctx, p, budgetMissedTerminal(now), false, nil, "budget")
		return
	}
	if !p.started {
		b.startRow(ctx, p, now)
		if p.done {
			return
		}
		row = p.row
	}
	// The year's folder, from the listing of the root this pass reads (P17, P117, P78, P192). Resolved again on a
	// retry from the live drive, whose root differs.
	plan, code := r.planYearFolder(ctx, row, b.cfg.Source.Mode, b.snap.ReadPath())
	if code != "" {
		b.finishPass(ctx, p, failTerm(code), false, nil, "year_folder")
		return
	}
	p.yf = plan
	r.recordYearFolder(ctx, row.ID, plan)
	readSrc := b.passSource(b.snap.ReadPath(), plan)
	driveSrc := b.passSource(b.cfg.Source.Path, plan)

	// S6: guards.
	s6 := b.tr.start("S6", row.ID, row.FY, map[string]any{"read_path": readSrc})
	defer s6.endIfOpen(flowtrace.Fail, "aborted")
	d6 := map[string]any{"source_volume": b.serialStep(ctx)}
	_ = r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.SetPhase(ctx, row.ID, "guards") })
	if !r.d.EnableGuards {
		// Only tests run without guards (production sets EnableGuards). Without the marker guard there is no
		// proof the destination is ours, so the test write is not made either.
		d6["guards"] = "off"
		b.targetOK = true // as before guards: the purge is not gated in tests without guards
		s6.end(flowtrace.Skip, "guards_off", d6)
		b.transferPass(ctx, p, readSrc, guardRunResult{Proceed: true})
		return
	}
	gr := r.runGuardsAndPlan(ctx, row, b.tgt, p.dir, b.cfg, readSrc, driveSrc, plan)
	if plan != nil && plan.Folder.Source != "" {
		// create_folder may have found or made the year's folder under another name (P182).
		readSrc = b.passSource(b.snap.ReadPath(), plan)
	}
	d6["verdicts"] = gr.Verdicts
	for _, v := range gr.Verdicts {
		if v.Guard == "TARGET" && (v.Verdict == "PASS" || v.Verdict == "ADOPTED") {
			b.targetOK = true // also when the pass then ends nothing_to_do or blocked by the source (R1-6)
		}
	}
	if !gr.Proceed {
		term := store.Terminal{Status: string(status.Failed), StatusReason: "fault", FaultCode: ptrStr(faults.CodeSYS13)}
		if gr.Terminal != nil {
			term = *gr.Terminal
		}
		outcome, reason := passTraceOutcome(term, "")
		s6.end(outcome, reason, d6)
		if status.Status(term.Status) == status.Abandoned {
			b.abandonAll(ctx)
			return
		}
		b.finishPass(ctx, p, term, gr.Retry || faultRetryable(term), nil, "guards")
		return
	}
	b.markerOK = true
	d6["dest_files"] = gr.DestFiles
	if vb, err := json.Marshal(map[string]any{"verdicts": gr.Verdicts}); err == nil {
		_ = r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.MergeDetail(ctx, row.ID, string(vb)) })
	}
	tw := b.testWrite(ctx, p)
	d6["test_write"] = tw.data
	if tw.stop || ctx.Err() != nil {
		s6.end(flowtrace.Stop, "stop", d6)
		b.abandonAll(ctx)
		return
	}
	if tw.fault != "" {
		s6.end(flowtrace.Fail, "test_write_"+tw.where, d6)
		b.finishPass(ctx, p, failTerm(tw.fault), faultRetryable(failTerm(tw.fault)), map[string]any{"test_write": map[string]any{"where": tw.where, "fault": tw.fault}}, "test_write")
		return
	}
	s6.end(flowtrace.OK, "", d6)

	b.transferPass(ctx, p, readSrc, gr)
}

// passLimit is the sync limit of pass p starting at now (FY-11, ARCHITECTURE s3, PLAN s3 step 4.2): the time left
// to the run's deadline divided by the passes left (this one included), capped by the transfer hours
// (schedule.PassLimit). It sets p.passEnd, which also bounds the rerun and, except on the last pass, the checks.
// Without a deadline (a manual run) the transfer hours alone limit the pass, as before. It returns the limit and
// the trace facts of the share.
func (b *backupRun) passLimit(p *passRow, now time.Time) (time.Duration, map[string]any) {
	maxCap := transferHours(b.kind, b.cfg)
	left := len(b.live())
	d := map[string]any{"position": p.pos, "of": len(b.rows), "passes_left": left, "cap_s": int64(maxCap / time.Second)}
	dl := p.row.DeadlineAt
	if dl == nil || left < 1 {
		d["limit_s"] = int64(maxCap / time.Second)
		d["share"] = "no_deadline"
		return maxCap, d
	}
	limit, err := schedule.PassLimit(maxCap, dl.Sub(now), left)
	if err != nil {
		limit = transferMaxDuration(maxCap, dl, now)
	}
	end := now.Add(limit)
	p.passEnd = &end
	d["time_left_s"] = int64(dl.Sub(now) / time.Second)
	d["share_s"] = int64(limit / time.Second)
	d["limit_s"] = int64(limit / time.Second)
	d["pass_end"] = end
	return limit, d
}

// shareLeft caps own by what is left of p's time share at now. The last pass of the run is not capped: on a
// check night the check gets the time that is left (P120). ok is false when the share is used up.
func (b *backupRun) shareLeft(p *passRow, own time.Duration) (time.Duration, bool) {
	if p.passEnd == nil || len(b.live()) <= 1 {
		return own, true
	}
	left := p.passEnd.Sub(b.r.now()) / time.Second * time.Second
	if left <= 0 {
		return 0, false
	}
	if left < own {
		return left, true
	}
	return own, true
}

// transferPass is S7 of one year once its guards passed.
func (b *backupRun) transferPass(ctx context.Context, p *passRow, readSrc string, gr guardRunResult) {
	r := b.r
	row := p.row
	detail := map[string]any{"read_path": readSrc}
	if len(gr.Verdicts) > 0 {
		detail["verdicts"] = gr.Verdicts
	}

	// Transfer-start check (spec 07 s6.4).
	if budgetGone(row.DeadlineAt, r.now()) {
		b.finishPass(ctx, p, budgetMissedTerminal(r.now()), false, nil, "budget")
		return
	}
	// A killed run's partial files in the NAS year folder are removed first (partial_leftovers experiment).
	cleanup := b.cleanPartials(ctx, p)
	if ctx.Err() != nil {
		// Stopped during the cleanup: no sync starts (the test-write stop path; abandonAll ends the row with S7, S7f).
		b.abandonAll(ctx)
		return
	}
	if cleanup != nil {
		detail["partial_cleanup"] = cleanup
	}
	syncStarted := r.now()
	var limit time.Duration
	var share map[string]any
	versionsAt, syncStep := syncStarted, "transfer"
	if p.live == nil {
		limit, share = b.passLimit(p, syncStarted)
	} else {
		// The retry from the live drive (P175): what is left of the pass's share, not a second share (FY-11),
		// and the first attempt's `_versions` folder (one folder for the night, ARCHITECTURE s6 d6).
		limit = transferMaxDuration(p.live.limit, &p.live.end, syncStarted)
		share = map[string]any{"attempt": liveRetryStep, "after": guard.SnapReasonRetryLive, "limit_s": int64(limit / time.Second)}
		versionsAt, syncStep = p.live.syncStarted, liveRetryStep
		detail["snapshot_lost"] = p.live.detail
		detail["without_snapshot"] = true
	}
	if limit < time.Second {
		// Never a zero --max-duration (rclone reads it as "no limit").
		b.finishPass(ctx, p, budgetMissedTerminal(syncStarted), false, detail, "budget")
		return
	}
	share["order"], share["read_path"] = row.PassOrder, readSrc
	s7 := b.tr.start("S7", row.ID, row.FY, share)
	defer s7.endIfOpen(flowtrace.Fail, "aborted")
	if p.live == nil {
		// The copy starts: the year's destination folder name is fixed now (P117). A failed write ends the pass
		// before the copy and before sync_started_at is set (R1-12).
		if err := r.rememberYearFolder(ctx, row, p.yf); err != nil {
			if ctx.Err() != nil {
				// A service stop during the write: abandoned like a stop during the sync, not a store fault.
				s7.end(flowtrace.Stop, "stop", nil)
				b.recordPass(ctx, p, store.Terminal{Status: string(status.Abandoned), StatusReason: r.stopReason()}, false, detail, nil)
				b.abandonAll(ctx)
				return
			}
			s7.end(flowtrace.Fail, "year_name", map[string]any{"err": err.Error()})
			b.recordPass(ctx, p, failTerm(faults.CodeSYS13), false, detail, nil)
			return
		}
		_ = r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.StartTransfer(ctx, row.ID, syncStarted) })
		_ = r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.SetMode(ctx, row.ID, transferModeSync, nil) })
	}

	remote := passRemote(b.tgt, row, p.yf)
	var backupDir string
	if v, ok := b.tgt.(target.Versioned); ok {
		// One `_versions` folder per night: the rerun and the live-drive retry use the first attempt's stamp. The
		// repair has its own (repairVersionsDir, R1-4).
		backupDir = v.VersionsDir(row.FY, versionsAt)
	}
	tree := rclone.TreeOpts{WholeDrive: b.cfg.Source.Mode == "whole_drive"}
	var hard time.Time
	if row.DeadlineAt != nil {
		hard = row.DeadlineAt.Add(HardKillGrace)
	}
	ta := rclone.TransferArgs{Kind: b.kind, Src: readSrc, Remote: remote, RunDir: p.dir.Path, Tree: tree, MaxDuration: limit,
		BwLimit: transferBWLimit(b.kind, b.cfg), BackupDir: backupDir}
	if syncStep != "transfer" {
		ta.LogStep = syncStep // its own log: the lost attempt's log stays as it was
	}
	args, err := rclone.BuildTransfer(ta)
	if err != nil {
		s7.end(flowtrace.Fail, "argv", map[string]any{"err": err.Error()})
		b.recordPass(ctx, p, failTerm(faults.CodeSYS13), false, detail, nil)
		return
	}

	// S7a: the sync.
	var s7aData map[string]any
	if cleanup != nil {
		s7aData = map[string]any{"partial_cleanup": cleanup}
	}
	s7a := b.tr.start("S7a", row.ID, row.FY, s7aData)
	first := b.runSync(ctx, p, syncStep, args, hard, readSrc)
	o, rs := attemptOutcome(first)
	s7a.end(o, rs, attemptData(first))
	if ctx.Err() != nil {
		s7.end(flowtrace.Stop, "stop", nil)
		b.recordPass(ctx, p, store.Terminal{Status: string(status.Abandoned), StatusReason: r.stopReason()}, false, detail, nil)
		b.abandonAll(ctx)
		return
	}

	// Snapshot lost during the sync (P175): retry the pass once from the live drive, guards included.
	snapState := b.snapshotAfterAttempt(ctx, p, first, limit, syncStarted)
	if snapState.retry {
		s7.end(flowtrace.Fail, guard.SnapReasonRetryLive, snapState.data)
		b.runPass(ctx, p)
		return
	}
	if snapState.data != nil {
		detail["snapshot_lost"] = snapState.data
		detail["without_snapshot"] = true
	}

	firstUpload, fuErr := FirstUploadState(ctx, r.d.Store, row.Target)
	if fuErr != nil {
		b.log.Warn("first upload state unreadable; not quiet", "err", fuErr.Error())
		firstUpload = false
	}
	var tp rclone.Fault
	if first.res.Exit != 0 {
		tp = rclone.TransportFault(b.kind, first.res.Summary.FinalAttemptErrors, first.res.StderrLines)
	}

	// S7b: the rerun decision, and S7c the rerun.
	var dec rclone.RerunDecision
	var second *attempt
	unreadable := map[string]bool{}
	if first.res.SpawnErr == nil && first.res.Killed == "" && first.res.Exit != 0 && first.res.Exit != 10 {
		dec, unreadable = b.decideRerun(ctx, p, first, readSrc, snapState)
		if dec.Allowed {
			second = b.rerun(ctx, p, ta, dec, hard, readSrc, detail)
			if ctx.Err() != nil {
				s7.end(flowtrace.Stop, "stop", nil)
				b.recordPass(ctx, p, store.Terminal{Status: string(status.Abandoned), StatusReason: r.stopReason()}, false, detail, nil)
				b.abandonAll(ctx)
				return
			}
		}
		detail["rerun"] = map[string]any{"allowed": dec.Allowed, "reason": dec.Reason, "conditions": dec.Conditions,
			"excluded": len(dec.Exclude), "refused": len(dec.Refused), "ran": second != nil}
	}
	pin := rclone.PassInput{First: first.ar, Rerun: dec, FirstUpload: firstUpload, Transport: tp}
	if second != nil {
		pin.Second = &second.ar
	}
	out := rclone.ClassifyPass(pin)
	st, reason := storedPassOutcome(out)
	fault := out.Fault
	detail["pass"] = map[string]any{"row": out.Row, "reason": out.Reason, "rerun_refused": out.RerunRefused}
	if dups := sourceDuplicates(first, second); len(dups) > 0 {
		// U1: rclone kept one of two source names that look the same and left the other out without an error.
		// Never silent: the run log names both forms escaped, and notify mails AAM-NAM-02 from this list.
		detail["source_duplicates"] = dups
		b.log.Error("two files have names that look identical; only one was backed up, rename one (U1)",
			"target", row.Target, "fy", row.FY, "paths", rclone.QuoteNames(dups))
	}
	detail["exit_code"] = first.res.Exit

	// Evidence of both attempts: copied files, deletions.
	evs := []rclone.Evidence{first.ev}
	if second != nil {
		evs = append(evs, second.ev)
	}
	copied := unionCopied(evs)
	if p.live != nil {
		// Files the lost attempt copied from the snapshot are checked too, against the drive the retry read. Its
		// stats and deletions stay out of the counts (rclone deletes nothing when the snapshot is lost [exp B3]);
		// they are in detail.snapshot_lost.
		copied = unionCopied([]rclone.Evidence{p.live.ev, {Copied: copied}})
	}
	dc := rclone.CountDeletions(mergeDeletions(evs), b.kind)
	dels := map[string]any{"files": dc.Files, "folders": dc.Top(10), "includes_renames": dc.IncludesRenames, "renames_excluded": dc.RenamesExcluded,
		"stats_known": dc.StatsKnown, "consistent": dc.Consistent}
	if st != status.Abandoned {
		lim := guard.DeletionLimits{MaxFiles: b.cfg.Guards.MaxDeleteFiles, PercentHundredths: int64(b.cfg.Guards.MaxDeletePercent), FloorFiles: b.cfg.Guards.MinDeleteFloorFiles}
		limit := guard.DeletionLimit(gr.DestFiles, lim)
		over := guard.OverDeletionLimit(int64(dc.Files), gr.DestFiles, lim)
		dels["limit"] = limit
		dels["dest_files_before"] = gr.DestFiles
		dels["over_limit"] = over
		if over {
			// A notice, never a block (P43): the deletions were applied; notify raises the critical mail.
			b.log.Warn("large deletion", "files", dc.Files, "limit", limit, "target", row.Target, "fy", row.FY)
		}
	}
	detail["deletions"] = dels

	// Locked or unreadable paths of the pass: the skipped list, or the probed-unreadable candidates. Left out when
	// the log was not read to its end, so notify reads the row as unknown, not as zero (14 s6.8).
	var skipped []rclone.SkipCandidate
	if st == status.SkippedFiles {
		skipped = out.Skipped
	}
	if first.res.SpawnErr == nil && first.res.Killed == "" && first.evErr == "" && first.ev.Stats != nil {
		var locked []string
		if st == status.SkippedFiles {
			for _, c := range skipped {
				if !c.Unsupported {
					locked = append(locked, c.Path)
				}
			}
		} else {
			for path := range unreadable {
				locked = append(locked, path)
			}
			sort.Strings(locked)
		}
		if lerr := recordLockedEvidence(detail, p.dir, dedupeFold(locked)); lerr != nil {
			delete(detail, "locked_count")
			delete(detail, "locked_paths")
		}
	}
	if len(skipped) > 0 {
		var sp []map[string]string
		var odd []string
		for _, c := range skipped {
			m := map[string]string{"path": c.Path, "kind": string(c.Kind)}
			if c.Unsupported {
				m["why"] = "unsupported_name"
				odd = append(odd, c.Path)
			}
			sp = append(sp, m)
		}
		detail["skipped"] = sp
		if len(odd) > 0 {
			// P159: names ending in a dot or a space, skipped; notify mails the list once (AAM-NAM-01).
			detail["unsupported_names"] = odd
		}
	}

	// S7d: quick hash check of the files both attempts copied, from the same read path.
	if st == status.Success || st == status.SkippedFiles {
		_ = r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.SetPhase(ctx, row.ID, "verify") })
		dv, aborted := b.quickCheck(ctx, p, copied, evs, readSrc, remote, skipped, syncStarted)
		if aborted {
			s7.end(flowtrace.Stop, "stop", nil)
			b.recordPass(ctx, p, store.Terminal{Status: string(status.Abandoned), StatusReason: r.stopReason()}, false, detail, nil)
			b.abandonAll(ctx)
			return
		}
		detail["verify"] = dv
		if !dv.Pass {
			detail["verify_transfer_status"] = string(st)
			st, reason, fault = status.CheckFailed, dv.Reason, dv.Fault
		}
	}

	// S7e: on a check night, the full check of the year on the same snapshot, repair, second check.
	// On a scheduled destination a "Run now" is never a check night: the weekly check follows the scheduled
	// night's backup (P88, P118). The check also runs on the nights after one that did not finish (P120), from the
	// stored records of this year. A manual-only destination has no check nights: its run (Run now, or the retry
	// of one) does the check when the last finished check of the year is 7 or more days old (P165).
	checkNight, checkDue := false, ""
	if r.d.CheckNight != nil {
		if mode, ok := b.cfg.DestMode(row.Target); ok && mode == schedule.ModeManual {
			checkNight, checkDue = verify.ManualCheckDue(r.now(), b.lastFinishedCheck(ctx, row))
		} else if row.Trigger != "manual" {
			hist, first := b.fullCheckHistory(ctx, row)
			checkNight, checkDue = verify.FullCheckDue(verify.FullCheckDueInput{Target: row.Target, ScheduledFor: row.ScheduledFor,
				History: hist, FirstRow: first, IsCheckNight: r.d.CheckNight})
		}
	}
	// P84: the old year's final backup includes a full comparison, whatever the night or trigger.
	want, why := verify.FullCheckWanted(checkNight, string(st))
	if !want && fy.FinalCompareRequired(b.cfg.Source.Mode, row.PassOrder, row.FY, r.now(), string(st)) {
		want, checkDue = true, verify.DueFinalBackup
	}
	if want {
		fc, aborted := b.fullCheck(ctx, p, readSrc, remote, backupDir, tree, skipped)
		if aborted {
			s7.end(flowtrace.Stop, "stop", nil)
			b.recordPass(ctx, p, store.Terminal{Status: string(status.Abandoned), StatusReason: r.stopReason()}, false, detail, nil)
			b.abandonAll(ctx)
			return
		}
		detail["full_check"] = fc
		detail["full_check_due"] = checkDue
		if fc.CheckFails {
			st, reason, fault = status.CheckFailed, "differences", faults.CodeCHK01
		}
	} else if checkNight {
		detail["full_check"] = map[string]any{"ran": false, "why": why}
		detail["full_check_due"] = checkDue
	}

	// S7f: record the row and the skipped paths.
	term := store.Terminal{Status: string(st), StatusReason: reason, FaultCode: ptrStr(fault), EndedAt: r.now(), DestFiles: &gr.DestFiles}
	var ft, bt, errs int64
	statsKnown := false
	for _, ev := range evs {
		if ev.Stats != nil {
			statsKnown = true
			ft += ev.Stats.Transfers
			bt += ev.Stats.Bytes
			errs = ev.Stats.Errors // the last attempt's errors
		}
	}
	if statsKnown {
		files := int64(dc.Files)
		term.FilesTransferred, term.BytesTransferred, term.Errors, term.FilesDeleted = &ft, &bt, &errs, &files
	}
	if out.Status == status.SkippedFiles && len(out.Skipped) > 0 {
		b.recordSkipped(ctx, row, lockedOnly(out.Skipped))
	}
	retry := st == status.Failed && (out.Retry || faultRetryable(term))
	b.recordPass(ctx, p, term, retry, detail, map[string]any{"deletions": dc.Files, "over_limit": dels["over_limit"], "skipped": len(skipped), "row": out.Row, "pass_reason": out.Reason})
	so, sr := passTraceOutcome(term, "")
	s7.end(so, sr, nil)
}

// fullCheckHistory is the full-check records of the earlier backup rows of row's destination and year (newest
// 20) and the oldest scheduled_for among those rows (any trigger), the stored facts verify.FullCheckDue reads.
// An unreadable history gives none and a zero first row: no retry and no catch-up of a missed check night
// (P224); the regular check night still runs.
func (b *backupRun) fullCheckHistory(ctx context.Context, row store.Run) ([]verify.FullCheckRecord, time.Time) {
	rows, err := b.r.d.Store.BackupRowsNewestFirst(ctx, row.Target, row.FY, 20)
	if err != nil {
		b.log.Warn("full check history unreadable; no retry or catch-up tonight", applog.KeyRunID, row.ID, "err", err.Error())
		return nil, time.Time{}
	}
	var out []verify.FullCheckRecord
	var first time.Time
	for _, h := range rows {
		if h.ID == row.ID {
			continue
		}
		if first.IsZero() || h.ScheduledFor.Before(first) {
			first = h.ScheduledFor
		}
		if h.Trigger == "manual" {
			continue
		}
		if rec, ok := verify.ParseFullCheckRecord(h.ScheduledFor, h.DetailJSON); ok {
			out = append(out, rec)
		}
	}
	return out, first
}

// lastFinishedCheck is when the last finished full check of row's destination and year happened (P165,
// verify.NewestFinishedCheck), or nil when none is recorded: the full checks of the newest 20 earlier backup
// rows (scheduled and manual alike, at their scheduled_for) and the newest finished "Verify now" (VERIFIED or
// AUDIT_FAILED, at its end). An unreadable history gives nil, so the check runs rather than being skipped.
func (b *backupRun) lastFinishedCheck(ctx context.Context, row store.Run) *time.Time {
	var recs []verify.FullCheckRecord
	rows, err := b.r.d.Store.BackupRowsNewestFirst(ctx, row.Target, row.FY, 20)
	if err != nil {
		b.log.Warn("full check history unreadable; the manual run checks", applog.KeyRunID, row.ID, "err", err.Error())
		return nil
	}
	for _, h := range rows {
		if h.ID == row.ID {
			continue
		}
		if rec, ok := verify.ParseFullCheckRecord(h.ScheduledFor, h.DetailJSON); ok {
			recs = append(recs, rec)
		}
	}
	a, err := b.r.d.Store.NewestTerminal(ctx, "weekly_audit", row.Target, row.FY)
	if err != nil {
		b.log.Warn("verify now history unreadable; the manual run checks", applog.KeyRunID, row.ID, "err", err.Error())
		return nil
	}
	if a != nil && a.EndedAt != nil {
		switch status.Status(a.Status) {
		case status.Verified:
			recs = append(recs, verify.FullCheckRecord{ScheduledFor: *a.EndedAt, Ran: true, Result: verify.FullVerified})
		case status.AuditFailed:
			recs = append(recs, verify.FullCheckRecord{ScheduledFor: *a.EndedAt, Ran: true, Result: verify.FullDifferences})
		case status.Success:
			if a.StatusReason != nil && *a.StatusReason == status.ReasonNothingToCompare {
				recs = append(recs, verify.FullCheckRecord{ScheduledFor: *a.EndedAt, Ran: true, Result: verify.FullNothingToCompare})
			}
		}
	}
	return verify.NewestFinishedCheck(recs)
}

// decideRerun is S7b: every condition of DecideRerun, with the program's own source-open probe of each candidate
// on the read path and the snapshot still listed. It returns the decision and the probed-unreadable paths.
func (b *backupRun) decideRerun(ctx context.Context, p *passRow, first attempt, readSrc string, ss snapAfter) (rclone.RerunDecision, map[string]bool) {
	row := p.row
	s7b := b.tr.start("S7b", row.ID, row.FY, nil)
	defer s7b.endIfOpen(flowtrace.Fail, "aborted")
	class := rclone.ClassifyDetailed(first.ev)
	probe := b.r.d.ProbeSource
	if probe == nil {
		probe = source.ProbeReadable
	}
	var probes []rclone.ProbeResult
	unreadable := map[string]bool{}
	var probeData []map[string]any
	if class.CappedCount() <= rclone.DefaultRerunCap { // P159: names ending in a dot or space do not count
		for _, c := range class.Candidates {
			if c.Unsupported {
				// P159: a name ending in a dot or a space; no probe can open it (DecideRerun needs none).
				probeData = append(probeData, map[string]any{"path": c.Path, "kind": c.Kind, "readable": false, "detail": "unsupported_name"})
				continue
			}
			ok, why := probe(readSrc, c.Path, c.Kind == rclone.SkipFolder)
			probes = append(probes, rclone.ProbeResult{Path: c.Path, Readable: ok})
			if !ok {
				unreadable[c.Path] = true
			}
			probeData = append(probeData, map[string]any{"path": c.Path, "kind": c.Kind, "readable": ok, "detail": why})
		}
	}
	// The snapshot facts of the attempt (snapshotAfterAttempt): it read a snapshot, and Windows still lists it.
	// The lease may since have been switched to the drive; the attempt's facts are what count here.
	inUse, exists, existsErr := ss.inUse, ss.listed, ss.listErr
	dec := rclone.DecideRerun(rclone.RerunInput{
		Exit:                first.res.Exit,
		Fatal:               first.ev.HasFatal(),
		Class:               class,
		SourceRootError:     first.ev.HasSourceRootError(),
		SnapshotInUse:       inUse,
		SnapshotStillExists: exists,
		Probes:              probes,
		Cap:                 rclone.DefaultRerunCap,
	})
	var excl, refused []string
	for _, c := range dec.Exclude {
		excl = append(excl, c.Path)
	}
	for _, c := range dec.Refused {
		refused = append(refused, c.Path)
	}
	data := map[string]any{"conditions": dec.Conditions, "excluded": excl, "refused": refused, "probes": probeData,
		"candidates": len(class.Candidates), "unknown_lines": len(class.Unknown), "snapshot_in_use": inUse, "snapshot_listed": exists}
	if existsErr != "" {
		data["snapshot_exists_error"] = existsErr
	}
	if dec.Allowed {
		s7b.end(flowtrace.OK, "", data)
	} else {
		s7b.end(flowtrace.Skip, dec.Reason, data)
	}
	return dec, unreadable
}

// liveRetryStep is the rclone step (and log name) of a pass retried from the live drive (P175).
const liveRetryStep = "live_retry"

// liveRetry is what the retry of a pass from the live drive keeps of the attempt that lost its snapshot.
type liveRetry struct {
	syncStarted time.Time       // the lost attempt's start: the night's `_versions` stamp
	limit       time.Duration   // the lost attempt's --max-duration
	end         time.Time       // the end of the lost attempt's share: the retry and its rerun end by then
	detail      map[string]any  // detail.snapshot_lost of the row
	ev          rclone.Evidence // the lost attempt's evidence (its copied files are checked too)
}

// snapAfter is the snapshot facts after a sync attempt: whether it read a snapshot, whether Windows still lists
// it, and, when the snapshot was lost, whether the pass is retried from the live drive.
type snapAfter struct {
	inUse   bool
	listed  bool
	listErr string
	retry   bool
	data    map[string]any // the facts of a lost snapshot (trace and detail.snapshot_lost); nil otherwise
}

// snapshotAfterAttempt asks Windows whether the snapshot is still listed after a failed attempt and applies
// guard.DecideSnapshotLost (P175). On a loss the lost snapshot is released, the rest of the run reads the drive
// (every live row says "without a snapshot", so AAM-SNP-01 counts this night), and, when allowed, p.live is set
// for the retry. One question to Windows per attempt: decideRerun reuses the answer.
func (b *backupRun) snapshotAfterAttempt(ctx context.Context, p *passRow, first attempt, limit time.Duration, syncStarted time.Time) snapAfter {
	ss := snapAfter{inUse: !b.snap.FromDrive()}
	end := syncStarted.Add(limit) // the end of the lost attempt's share (its --max-duration)
	in := guard.SnapshotLostInput{
		SnapshotInUse:  ss.inUse,
		AlreadyRetried: p.live != nil,
		Exit:           first.res.Exit,
		Ended:          first.res.SpawnErr != nil || first.res.Killed != "",
	}
	dec := guard.DecideSnapshotLost(in)
	if dec.NeedListing {
		ok, err := b.snap.Exists(ctx)
		switch {
		case err != nil: // an error is never "still there" nor "gone"
			in.Listing, ss.listErr = guard.ListingUnknown, err.Error()
		case ok:
			in.Listing, ss.listed = guard.ListingListed, true
		default:
			in.Listing = guard.ListingGone
		}
		in.TimeLeft = transferMaxDuration(limit, &end, b.r.now())
		dec = guard.DecideSnapshotLost(in)
	}
	if !dec.Lost {
		return ss
	}
	lost := b.snap
	drive := drivePath(lost, b.cfg.Source.Path)
	data := map[string]any{"reason": dec.Reason, "retry_from_drive": dec.Retry, "snapshot_id": lost.ID(), "drive": drive,
		"time_left_s": int64(in.TimeLeft / time.Second), "lost_attempt": attemptData(first)}
	// The snapshot is gone; its ledger row and name are closed now (a failed release is left for the cleanup).
	if err := lost.Release(context.WithoutCancel(ctx)); err != nil {
		data["release_error"] = err.Error()
	} else {
		data["released"] = true
	}
	b.snap = lostSnapshot{lost: lost, drive: drive}
	b.mergeAll(ctx, map[string]any{"snapshot": b.snap.Facts(), "without_snapshot": true}, 0)
	if bs, err := json.Marshal(map[string]any{"snapshot_lost": data}); err == nil {
		id := p.row.ID
		_ = b.r.d.Store.Write(ctx, func(tx *store.Tx) error { return tx.MergeDetail(ctx, id, string(bs)) })
	}
	b.log.Warn("snapshot lost during the sync; the run reads the drive from now on (P175)", applog.KeyRunID, p.row.ID,
		"fy", p.row.FY, "retry_from_drive", dec.Retry, "reason", dec.Reason)
	ss.data = data
	if dec.Retry {
		ss.retry = true
		p.live = &liveRetry{syncStarted: syncStarted, limit: limit, end: end, detail: data, ev: first.ev}
	}
	return ss
}

// cleanPartials deletes rclone's partial files (`<name>.<8 hex>.aampartial`) from the pass's NAS year folder
// before the sync, with rclone's own delete and a filter that matches nothing else (rclone.BuildPartialCleanup).
// A killed rclone (power cut, hard kill) leaves them; the next sync would otherwise fail to move them into
// `_versions` and end PARTIAL (docs/experiments/2026-12-04_partial_leftovers.md). It runs only after the guards
// passed (the marker proved the share is ours) and only on the NAS: the cloud makes no partial files. A failure is
// recorded and the sync goes ahead: the sync reports its own errors. nil means no cleanup ran.
func (b *backupRun) cleanPartials(ctx context.Context, p *passRow) map[string]any {
	if b.kind != rclone.KindSMB || !b.r.d.EnableGuards {
		return nil
	}
	remote := passRemote(b.tgt, p.row, p.yf)
	step := rclone.PartialCleanupStep
	if p.live != nil {
		step = rclone.PartialCleanupRetryStep // its own log: the first cleanup's log stays as it was
	}
	d := map[string]any{"folder": remote}
	args, err := rclone.BuildPartialCleanup(b.kind, remote, p.dir.Path, step)
	if err != nil {
		d["error"] = "argv: " + err.Error()
		return d
	}
	lim, ok := b.r.budgetOf(p.row).limit(rclone.StepLimitSize)
	if !ok {
		d["error"] = "budget"
		return d
	}
	res, rerr := b.r.d.Tool.Run(ctx, rclone.Request{Step: step, Args: args, Env: b.tgt.Env(),
		RunDir: p.dir.Path, Limit: lim, Redact: b.tgt.RedactValues()})
	if rerr != nil {
		d["error"] = rerr.Error()
		return d
	}
	out := rclone.ReadPartialCleanup(res, p.dir.Path, step)
	d["exit"] = res.Exit
	d["deleted"] = len(out.Deleted)
	if len(out.Deleted) > 0 {
		paths := out.Deleted
		if len(paths) > 20 {
			paths = paths[:20]
		}
		d["paths"] = paths
	}
	if out.NoFolder {
		d["no_folder"] = true
	}
	if out.Err != "" {
		d["error"] = out.Err
		b.log.Warn("partial file cleanup failed; the sync goes ahead", "target", p.row.Target, "fy", p.row.FY, "err", out.Err)
	} else if len(out.Deleted) > 0 {
		b.log.Info("removed partial files left by an interrupted run", "target", p.row.Target, "fy", p.row.FY, "files", len(out.Deleted))
	}
	return d
}

// rerun is S7c: one more sync with the exclude list, the same `_versions` folder and what is left of the limit.
// nil means the rerun did not run (an exclude list that cannot be built, no time left): the pass is PARTIAL.
func (b *backupRun) rerun(ctx context.Context, p *passRow, ta rclone.TransferArgs, dec rclone.RerunDecision, hard time.Time, readSrc string, detail map[string]any) *attempt {
	r := b.r
	row := p.row
	s7c := b.tr.start("S7c", row.ID, row.FY, nil)
	defer s7c.endIfOpen(flowtrace.Fail, "aborted")
	list, err := rclone.BuildExcludeList(dec.Exclude)
	if err != nil {
		detail["rerun_not_run"] = "exclude_list: " + err.Error()
		s7c.end(flowtrace.Skip, "exclude_list", map[string]any{"err": err.Error()})
		return nil
	}
	file := filepath.Join(p.dir.Path, "exclude.txt")
	if err := os.WriteFile(file, list, 0o600); err != nil {
		detail["rerun_not_run"] = "exclude_file: " + err.Error()
		s7c.end(flowtrace.Skip, "exclude_file", map[string]any{"err": err.Error()})
		return nil
	}
	now := r.now()
	if budgetGone(row.DeadlineAt, now) {
		detail["rerun_not_run"] = "budget"
		s7c.end(flowtrace.Skip, "budget", nil)
		return nil
	}
	// What is left of the pass's share, not a second share (FY-11).
	end := row.DeadlineAt
	if p.passEnd != nil {
		end = p.passEnd
	}
	if p.live != nil {
		end = &p.live.end // a pass retried from the drive keeps the lost attempt's share (P175)
	}
	ta.MaxDuration = transferMaxDuration(ta.MaxDuration, end, now)
	if ta.MaxDuration < time.Second {
		detail["rerun_not_run"] = "budget"
		s7c.end(flowtrace.Skip, "budget", nil)
		return nil
	}
	ta.LogStep = "rerun"
	ta.ExcludeFrom = file
	args, err := rclone.BuildTransfer(ta)
	if err != nil {
		detail["rerun_not_run"] = "argv: " + err.Error()
		s7c.end(flowtrace.Skip, "argv", map[string]any{"err": err.Error()})
		return nil
	}
	a := b.runSync(ctx, p, "rerun", args, hard, readSrc)
	o, rs := attemptOutcome(a)
	d := attemptData(a)
	d["exclude_rules"] = strings.Count(string(list), "\n")
	s7c.end(o, rs, d)
	return &a
}

func unionCopied(evs []rclone.Evidence) []string {
	seen := map[string]bool{}
	var out []string
	for _, ev := range evs {
		for _, c := range ev.Copied {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}

// mergeDeletions joins the deletion lines of both attempts (an object is counted once) with the last stats.
func mergeDeletions(evs []rclone.Evidence) rclone.Evidence {
	var m rclone.Evidence
	nas, cloud, dirs := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var deletes int64
	statsAll := true
	for _, ev := range evs {
		for _, o := range ev.NASDeleted {
			if !nas[o] {
				nas[o] = true
				m.NASDeleted = append(m.NASDeleted, o)
			}
		}
		for _, o := range ev.CloudDeleted {
			if !cloud[o] {
				cloud[o] = true
				m.CloudDeleted = append(m.CloudDeleted, o)
			}
		}
		m.Renames = append(m.Renames, ev.Renames...)
		for _, o := range ev.RemovedDirs {
			if !dirs[o] {
				dirs[o] = true
				m.RemovedDirs = append(m.RemovedDirs, o)
			}
		}
		if ev.Stats == nil {
			statsAll = false
		} else {
			deletes += ev.Stats.Deletes
		}
	}
	if statsAll && len(evs) > 0 {
		st := *evs[len(evs)-1].Stats
		st.Deletes = deletes
		m.Stats = &st
	}
	return m
}

// recordSkipped writes the pass's skipped paths per destination and year (ARCHITECTURE s6 [d6]).
func (b *backupRun) recordSkipped(ctx context.Context, row store.Run, skipped []rclone.SkipCandidate) {
	night := verify.NightDate(row.ScheduledFor)
	prev := ""
	if t, err := time.Parse("2006-01-02", night); err == nil {
		prev = t.AddDate(0, 0, -1).Format("2006-01-02")
	}
	in := make([]store.SkippedPathIn, 0, len(skipped))
	for _, c := range skipped {
		in = append(in, store.SkippedPathIn{Path: c.Path, Kind: string(c.Kind), Msg: c.Msg})
	}
	if err := b.r.d.Store.RecordSkippedPaths(ctx, store.SkippedRecord{Target: row.Target, FY: row.FY, Night: night, PrevNight: prev, RunID: row.ID, Paths: in}); err != nil {
		b.log.Warn("skipped paths not recorded", applog.KeyRunID, row.ID, "err", err.Error())
	}
}

// lockedOnly drops the unsupported names (P159) from a skipped list: they are not locked files, so they do not
// count toward AAM-LCK-01's nights; AAM-NAM-01 lists them instead.
func lockedOnly(skipped []rclone.SkipCandidate) []rclone.SkipCandidate {
	var out []rclone.SkipCandidate
	for _, c := range skipped {
		if !c.Unsupported {
			out = append(out, c)
		}
	}
	return out
}

// dedupeFold drops paths that differ from an earlier one only in letter case (Windows paths), keeping the first
// spelling and the order.
func dedupeFold(paths []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		k := strings.ToLower(p)
		if !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out
}

// sourceDuplicates is the distinct objects of the "Duplicate object found in source" lines of the pass's
// attempts (U1), in log order.
func sourceDuplicates(first attempt, second *attempt) []string {
	var out []string
	seen := map[string]bool{}
	add := func(ev rclone.Evidence) {
		for _, d := range ev.SourceDuplicates {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	add(first.ev)
	if second != nil {
		add(second.ev)
	}
	return out
}
