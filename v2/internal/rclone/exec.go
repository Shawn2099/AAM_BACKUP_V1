package rclone

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aam/internal/runlog"
	"aam/internal/winsys"
)

// Tool executes rclone.exe safely inside a Job Object with live log tailing and kill guards.
type Tool struct {
	exe       string
	now       func() time.Time
	stopGrace time.Duration
	logger    *slog.Logger
	tailPoll  time.Duration
	outputCap int64
	proxy     string
}

// NewTool constructs a Tool.
func NewTool(exe string, now func() time.Time, stopGrace time.Duration, log *slog.Logger) *Tool {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	return &Tool{
		exe:       exe,
		now:       now,
		stopGrace: stopGrace,
		logger:    log,
		tailPoll:  LogTailPoll,
		outputCap: OutputCap,
	}
}

// WithProxy sets the proxy rclone runs through (config network.proxy, 2.1 B12): empty or an http://host:port URL.
// It reaches only the environment of the rclone child process (ProxyEnv), never the service's own.
func (t *Tool) WithProxy(proxy string) *Tool {
	t.proxy = proxy
	return t
}

// Proxy returns the proxy set with WithProxy ("" = none).
func (t *Tool) Proxy() string { return t.proxy }

// StopGrace returns the stop grace the Tool was built with: how long a stopping rclone run may take before it is killed.
func (t *Tool) StopGrace() time.Duration { return t.stopGrace }

// Request configures one Tool.Run invocation.
type Request struct {
	Step          string
	Args          []string
	Env           []string
	RunDir        string
	Limit         time.Duration
	HardDeadline  time.Time
	StallWatch    bool
	NoOutputLimit time.Duration
	Redact        []string
	Handler       Handler
}

// Result holds the outcome and parsed log data of one Tool.Run invocation.
type Result struct {
	Step            string
	Argv            []string
	EnvNames        []string
	SpawnErr        error
	SpawnStage      string
	Killed          string
	Exit            int
	StartedAt       time.Time
	EndedAt         time.Time
	Stats           *Stats
	Summary         Summary
	StderrLines     []string
	StdoutPath      string
	StdoutOffset    int64
	StdoutTruncated bool
	StderrTruncated bool
	LogPath         string
	CommandLogErr   error
}

var validRequestSteps = map[string]bool{
	"version": true, "probe": true, "marker_read": true, "marker_write": true, "probe_object": true, "probe_object_delete": true,
	"size": true, "transfer": true, "check": true, "audit": true, "restore": true, "restore_list": true,
	"rerun": true, "live_retry": true, "full_check": true, "repair": true, "recheck": true, PartialCleanupStep: true, PartialCleanupRetryStep: true,
}

type capWriter struct {
	w         io.Writer
	limit     int64
	written   int64
	truncated bool
}

func (c *capWriter) Write(p []byte) (int, error) {
	origLen := len(p)
	if c.written >= c.limit {
		c.truncated = true
		return origLen, nil
	}
	rem := c.limit - c.written
	if int64(len(p)) > rem {
		p = p[:rem]
		c.truncated = true
	}
	n, err := c.w.Write(p)
	c.written += int64(n)
	if err != nil {
		return n, err
	}
	return origLen, nil
}

// proxyVars are the proxy variables of the machine that ChildEnv never passes on, so that the proxy of an rclone run
// is the configured one or none, and never depends on the machine's variables (2.1 B12).
var proxyVars = map[string]bool{"HTTP_PROXY": true, "HTTPS_PROXY": true, "ALL_PROXY": true, "NO_PROXY": true}

// ProxyEnv returns the proxy variables for an rclone child: both set to proxy, or none when proxy is empty.
func ProxyEnv(proxy string) []string {
	if proxy == "" {
		return nil
	}
	return []string{"HTTPS_PROXY=" + proxy, "HTTP_PROXY=" + proxy}
}

// ChildEnv filters parent RCLONE_* and proxy variables and merges add on top deterministically.
func ChildEnv(parent, add []string) []string {
	addNames := make(map[string]bool, len(add))
	for _, e := range add {
		if idx := strings.IndexByte(e, '='); idx > 0 {
			addNames[strings.ToUpper(e[:idx])] = true
		}
	}
	out := make([]string, 0, len(parent)+len(add))
	for _, e := range parent {
		if strings.HasPrefix(e, "=") {
			out = append(out, e)
			continue
		}
		idx := strings.IndexByte(e, '=')
		if idx <= 0 {
			out = append(out, e)
			continue
		}
		upperName := strings.ToUpper(e[:idx])
		if strings.HasPrefix(upperName, "RCLONE_") || proxyVars[upperName] || addNames[upperName] {
			continue
		}
		out = append(out, e)
	}
	out = append(out, add...)
	return out
}

// Run executes one rclone command.
func (t *Tool) Run(ctx context.Context, req Request) (Result, error) {
	if !validRequestSteps[req.Step] || req.RunDir == "" || !filepath.IsAbs(req.RunDir) || len(req.Args) == 0 {
		return Result{}, fmt.Errorf("%w: step=%q runDir=%q args=%d", ErrBadRequest, req.Step, req.RunDir, len(req.Args))
	}

	startedAt := t.now()
	argv := append([]string{t.exe}, req.Args...)
	envNames := make([]string, 0, len(req.Env))
	for _, e := range req.Env {
		if idx := strings.IndexByte(e, '='); idx > 0 {
			envNames = append(envNames, e[:idx])
		} else {
			envNames = append(envNames, e)
		}
	}

	res := Result{
		Step:      req.Step,
		Argv:      argv,
		EnvNames:  envNames,
		Exit:      -1,
		StartedAt: startedAt,
		LogPath:   findLogFileArg(req.Args),
	}

	var logOffset int64
	if res.LogPath != "" {
		if info, err := os.Stat(res.LogPath); err == nil {
			logOffset = info.Size()
		}
	}

	stdoutPath := filepath.Join(req.RunDir, req.Step+".stdout")
	stderrPath := filepath.Join(req.RunDir, req.Step+".stderr")
	res.StdoutPath = stdoutPath

	stdoutFile, err := os.OpenFile(stdoutPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		res.SpawnErr = err
		res.SpawnStage = "files"
		t.finishCommandLog(&res, req)
		return res, nil
	}
	if info, err := stdoutFile.Stat(); err == nil {
		res.StdoutOffset = info.Size()
	}

	stderrFile, err := os.OpenFile(stderrPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		_ = stdoutFile.Close()
		res.SpawnErr = err
		res.SpawnStage = "files"
		t.finishCommandLog(&res, req)
		return res, nil
	}
	var stderrOffset int64
	if info, err := stderrFile.Stat(); err == nil {
		stderrOffset = info.Size()
	}

	if !req.HardDeadline.IsZero() && !req.HardDeadline.After(startedAt) {
		_ = stdoutFile.Close()
		_ = stderrFile.Close()
		res.Killed = "deadline"
		t.finishCommandLog(&res, req)
		return res, nil
	}

	job, err := winsys.NewKillOnCloseJob()
	if err != nil {
		_ = stdoutFile.Close()
		_ = stderrFile.Close()
		res.SpawnErr = err
		res.SpawnStage = "job"
		t.finishCommandLog(&res, req)
		return res, nil
	}

	outCap := &capWriter{w: stdoutFile, limit: t.outputCap}
	errCap := &capWriter{w: stderrFile, limit: t.outputCap}
	cmd := exec.Command(t.exe, req.Args...)
	cmd.Dir = req.RunDir
	cmd.Env = ChildEnv(os.Environ(), append(append([]string(nil), req.Env...), ProxyEnv(t.proxy)...))
	cmd.Stdout = outCap
	cmd.Stderr = errCap
	cmd.SysProcAttr = winsys.HideWindowAttr()

	if err := cmd.Start(); err != nil {
		_ = job.Close()
		_ = stdoutFile.Close()
		_ = stderrFile.Close()
		res.SpawnErr = err
		res.SpawnStage = "start"
		t.finishCommandLog(&res, req)
		return res, nil
	}

	if err := job.Assign(cmd.Process); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = job.Close()
		_ = stdoutFile.Close()
		_ = stderrFile.Close()
		res.SpawnErr = err
		res.SpawnStage = "assign"
		t.finishCommandLog(&res, req)
		return res, nil
	}

	// Start tail goroutine if LogPath is set
	scanner := NewScanner(req.Handler)
	stallCh := make(chan string, 1)
	stopTail := make(chan struct{})
	var tailWG sync.WaitGroup
	if res.LogPath != "" {
		tailWG.Add(1)
		go func() {
			defer tailWG.Done()
			t.tailLog(res.LogPath, logOffset, req, scanner, stallCh, stopTail)
		}()
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	var wallCh, deadlineCh, stopGraceCh <-chan time.Time
	var wallTimer, deadlineTimer, stopGraceTimer *time.Timer
	if req.Limit > 0 {
		wallTimer = time.NewTimer(req.Limit)
		defer wallTimer.Stop()
		wallCh = wallTimer.C
	}
	if !req.HardDeadline.IsZero() {
		d := req.HardDeadline.Sub(startedAt)
		if d < 0 {
			d = 0
		}
		deadlineTimer = time.NewTimer(d)
		defer deadlineTimer.Stop()
		deadlineCh = deadlineTimer.C
	}

	ctxDone := ctx.Done()
	var waitErr error
	killed := ""
loop:
	for {
		select {
		case waitErr = <-waitCh:
			break loop
		case <-wallCh:
			killed = "wall"
			_ = job.Close()
			waitErr = <-waitCh
			break loop
		case <-deadlineCh:
			killed = "deadline"
			_ = job.Close()
			waitErr = <-waitCh
			break loop
		case <-stallCh:
			killed = "stall"
			_ = job.Close()
			waitErr = <-waitCh
			break loop
		case <-ctxDone:
			ctxDone = nil
			if t.stopGrace <= 0 {
				killed = "stop"
				_ = job.Close()
				waitErr = <-waitCh
				break loop
			}
			stopGraceTimer = time.NewTimer(t.stopGrace)
			defer stopGraceTimer.Stop()
			stopGraceCh = stopGraceTimer.C
		case <-stopGraceCh:
			killed = "stop"
			_ = job.Close()
			waitErr = <-waitCh
			break loop
		}
	}

	close(stopTail)
	tailWG.Wait()
	_ = stdoutFile.Close()
	_ = stderrFile.Close()
	_ = job.Close()

	res.Killed = killed
	res.StdoutTruncated = outCap.truncated
	res.StderrTruncated = errCap.truncated
	if killed == "" {
		if cmd.ProcessState != nil {
			res.Exit = cmd.ProcessState.ExitCode()
		} else if waitErr == nil {
			res.Exit = 0
		}
	}
	res.Summary, res.Stats = scanner.Finish()
	res.StderrLines = readStderrLines(stderrPath, stderrOffset, FinalErrorsKept)
	t.finishCommandLog(&res, req)
	return res, nil
}

func (t *Tool) tailLog(logPath string, offset int64, req Request, scanner *Scanner, stallCh chan<- string, stop <-chan struct{}) {
	var f *os.File
	defer func() {
		if f != nil {
			_ = f.Close()
		}
	}()

	var detector *StallDetector
	if req.StallWatch {
		detector = NewStallDetector(StallLines)
	}
	lastGrowth := t.now()
	var buf []byte
	stallSent := false

	feedBytes := func(chunk []byte, flush bool) {
		buf = append(buf, chunk...)
		for {
			idx := bytes.IndexByte(buf, '\n')
			if idx < 0 {
				break
			}
			line := buf[:idx]
			buf = buf[idx+1:]
			l := ParseLine(line)
			scanner.Feed(l)
			if l.Stats != nil {
				if req.Handler != nil {
					req.Handler.Progress(ProgressOf(*l.Stats, t.now()))
				}
				if detector != nil && !stallSent && detector.Observe(*l.Stats) {
					stallSent = true
					select {
					case stallCh <- "no_progress":
					default:
					}
				}
			}
		}
		if flush && len(buf) > 0 {
			l := ParseLine(buf)
			buf = nil
			scanner.Feed(l)
			if l.Stats != nil && req.Handler != nil {
				req.Handler.Progress(ProgressOf(*l.Stats, t.now()))
			}
		}
	}

	readAvail := func(flush bool) {
		if f == nil {
			opened, err := os.Open(logPath)
			if err != nil {
				return
			}
			if offset > 0 {
				_, _ = opened.Seek(offset, io.SeekStart)
			}
			f = opened
		}
		tmp := make([]byte, 32*1024)
		grew := false
		for {
			n, err := f.Read(tmp)
			if n > 0 {
				grew = true
				offset += int64(n)
				feedBytes(tmp[:n], false)
			}
			if err != nil {
				break
			}
		}
		if grew {
			lastGrowth = t.now()
		}
		if flush {
			feedBytes(nil, true)
		}
	}

	ticker := time.NewTicker(t.tailPoll)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			readAvail(true)
			return
		case <-ticker.C:
			readAvail(false)
			if req.StallWatch && req.NoOutputLimit > 0 && !stallSent && t.now().Sub(lastGrowth) >= req.NoOutputLimit {
				stallSent = true
				select {
				case stallCh <- "no_output":
				default:
				}
			}
		}
	}
}

func (t *Tool) finishCommandLog(res *Result, req Request) {
	res.EndedAt = t.now()
	var limitS int64
	if req.Limit > 0 {
		limitS = int64(req.Limit / time.Second)
	} else if !req.HardDeadline.IsZero() && req.HardDeadline.After(res.StartedAt) {
		limitS = int64(req.HardDeadline.Sub(res.StartedAt) / time.Second)
	}
	spawnErrText := ""
	if res.SpawnErr != nil {
		spawnErrText = res.SpawnErr.Error()
	}
	dir, err := runlog.Open(req.RunDir)
	if err != nil {
		res.CommandLogErr = err
		t.logger.Warn("command record not written", "event", "rclone", "step", req.Step, "dir", req.RunDir, "err", err.Error())
		return
	}
	err = runlog.AppendCommand(dir, runlog.Command{
		Time:       res.StartedAt,
		Step:       req.Step,
		Argv:       res.Argv,
		Env:        res.EnvNames,
		Exit:       res.Exit,
		SpawnError: spawnErrText,
		Killed:     res.Killed,
		LimitS:     limitS,
		DurationMS: res.EndedAt.Sub(res.StartedAt).Milliseconds(),
	}, req.Redact)
	if err != nil {
		res.CommandLogErr = err
		t.logger.Warn("command record not written", "event", "rclone", "step", req.Step, "dir", req.RunDir, "err", err.Error())
	}
}

// ReadStdout reads up to max bytes of this invocation's stdout from StdoutOffset.
func ReadStdout(r Result, max int64) ([]byte, error) {
	if r.StdoutPath == "" {
		return nil, errors.New("rclone: empty StdoutPath")
	}
	f, err := os.Open(r.StdoutPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if r.StdoutOffset > 0 {
		if _, err := f.Seek(r.StdoutOffset, io.SeekStart); err != nil {
			return nil, err
		}
	}
	return io.ReadAll(io.LimitReader(f, max))
}

func findLogFileArg(args []string) string {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "--log-file" {
			return args[i+1]
		}
	}
	return ""
}

func readStderrLines(path string, offset int64, limit int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return nil
		}
	}
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		s := strings.TrimRight(sc.Text(), "\r")
		if s == "" {
			continue
		}
		lines = append(lines, s)
		if len(lines) >= limit {
			break
		}
	}
	return lines
}
