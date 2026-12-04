package runner_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"

	"aam/internal/core/runner"
	"aam/internal/rclone"
)

// withLog wraps a scripted fake rclone so that a sync step ("transfer", "rerun") leaves the JSON log that real
// rclone writes: one error line per final-attempt error and locked path, a "Copied (new)" line per path the fake
// reported to the handler, and the final stats object. The run pipeline reads its evidence from that log, as in
// production. A fake that writes its own log is left alone.
func withLog(inner runner.RcloneRunner) runner.RcloneRunner { return &logWriter{inner: inner} }

type logWriter struct{ inner runner.RcloneRunner }

func (l *logWriter) CheckVersion(ctx context.Context, runDir string) (string, string) {
	return l.inner.CheckVersion(ctx, runDir)
}

type copyRecorder struct {
	mu    sync.Mutex
	paths []string
	next  rclone.Handler
}

func (c *copyRecorder) Copied(p string) {
	c.mu.Lock()
	c.paths = append(c.paths, p)
	c.mu.Unlock()
	if c.next != nil {
		c.next.Copied(p)
	}
}

func (c *copyRecorder) Progress(p rclone.Progress) {
	if c.next != nil {
		c.next.Progress(p)
	}
}

func (l *logWriter) Run(ctx context.Context, req rclone.Request) (rclone.Result, error) {
	if req.Step == "probe_object" || req.Step == "probe_object_delete" {
		// The destination test write (P149) succeeds unless a test scripts it with its own tool.
		return rclone.Result{Step: req.Step, Exit: 0}, nil
	}
	if req.Step == "check" {
		return l.runCheck(ctx, req)
	}
	sync := req.Step == "transfer" || req.Step == "rerun"
	var rec *copyRecorder
	if sync {
		rec = &copyRecorder{next: req.Handler}
		req.Handler = rec
	}
	res, err := l.inner.Run(ctx, req)
	if !sync || err != nil || res.SpawnErr != nil {
		return res, err
	}
	path := rclone.LogPath(req.RunDir, req.Step)
	if _, serr := os.Stat(path); serr == nil {
		return res, err
	}
	nas := false
	for _, a := range req.Args {
		if a == "--backup-dir" {
			nas = true
		}
	}
	writeFakeLog(path, res, rec.paths, nas)
	return res, err
}

// runCheck runs the fake's quick check. A clean check (exit 0) that wrote no --combined file gets the one real
// rclone writes: "= <path>" for every file of the --files-from-raw list (the quick check passes only when every
// copied file was compared, review R1-5). A fake that wrote its own file is left alone.
func (l *logWriter) runCheck(ctx context.Context, req rclone.Request) (rclone.Result, error) {
	res, err := l.inner.Run(ctx, req)
	if err != nil || res.Exit != 0 || res.Killed != "" || res.SpawnErr != nil {
		return res, err
	}
	comb, list := argAfter(req.Args, "--combined"), argAfter(req.Args, "--files-from-raw")
	if comb == "" || list == "" {
		return res, err
	}
	if fi, serr := os.Stat(comb); serr == nil && fi.Size() > 0 {
		return res, err
	}
	b, rerr := os.ReadFile(list)
	if rerr != nil {
		return res, err
	}
	var out strings.Builder
	for _, p := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if p != "" {
			out.WriteString("= " + p + "\n")
		}
	}
	_ = os.WriteFile(comb, []byte(out.String()), 0o600)
	return res, err
}

// writeFakeLog writes the log lines of a fake result.
// nas: the NAS fakes of the old tests report copied files through the handler or CopiedCount; the cloud fakes
// only give stats, so their transfers are named.
func writeFakeLog(path string, res rclone.Result, copied []string, nas bool) {
	var lines [][]byte
	add := func(m map[string]any) {
		b, _ := json.Marshal(m)
		lines = append(lines, b)
	}
	n := res.Summary.CopiedCount
	if n == 0 && !nas && res.Stats != nil && res.Summary.FinalErrorCount == 0 && len(res.Summary.FinalAttemptErrors) == 0 {
		n = res.Stats.Transfers
	}
	if len(copied) == 0 && n > 0 {
		// Real rclone logs one "Copied" line per transfer; a fake that only gives the count gets named files.
		for i := int64(1); i <= n; i++ {
			copied = append(copied, "file"+jsonNum(i)+".txt")
		}
	}
	for _, p := range copied {
		add(map[string]any{"level": "info", "msg": "Copied (new)", "object": p, "objectType": "*local.Object"})
	}
	if res.Stats != nil {
		// One deletion line per deleted file, as rclone logs them (counted by rclone.CountDeletions).
		msg := "Deleted"
		if nas {
			msg = "Moved into backup dir"
		}
		for i := int64(1); i <= res.Stats.Deletes; i++ {
			add(map[string]any{"level": "info", "msg": msg, "object": "deleted" + jsonNum(i) + ".txt", "objectType": "*local.Object"})
		}
	}
	for _, e := range res.Summary.FinalAttemptErrors {
		lvl := e.Level
		if lvl == "" {
			lvl = "error"
		}
		add(map[string]any{"level": lvl, "msg": e.Msg, "object": e.Object, "objectType": e.ObjectType})
	}
	seen := map[string]bool{}
	for _, e := range res.Summary.FinalAttemptErrors {
		seen[e.Object] = true
	}
	for _, p := range res.Summary.LockedPaths {
		if seen[p] {
			continue
		}
		add(map[string]any{"level": "error", "msg": "Failed to copy: failed to open source object: The process cannot access the file because it is being used by another process.",
			"object": p, "objectType": "*local.Object"})
	}
	if res.Stats != nil && res.Killed == "" {
		s := res.Stats
		add(map[string]any{"level": "notice", "msg": "stats", "stats": map[string]any{
			"bytes": s.Bytes, "checks": s.Checks, "deletes": s.Deletes, "deletedDirs": s.DeletedDirs, "errors": s.Errors,
			"listed": s.Listed, "renames": s.Renames, "totalBytes": s.TotalBytes, "totalChecks": s.TotalChecks,
			"totalTransfers": s.TotalTransfers, "transfers": s.Transfers, "fatalError": s.FatalError, "retryError": s.RetryError}})
	}
	var out []byte
	for _, l := range lines {
		out = append(out, l...)
		out = append(out, '\n')
	}
	_ = os.WriteFile(path, out, 0o600)
}

func jsonNum(i int64) string {
	b, _ := json.Marshal(i)
	return string(b)
}
