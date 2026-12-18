package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AAM Cloud Setup does its Google work with Google's own command line tool, gcloud (P309). The kit carries the Google
// Cloud CLI for Windows (bundled Python) in the folder "gcloud" next to AAMCloudSetup.exe. The tool starts the bundled
// python.exe with gcloud's lib\gcloud.py directly, not gcloud.cmd: cmd.exe would read characters such as & ! % in a
// firm name or an e-mail address as commands.
//
// Every gcloud run gets a clean environment (an allow list, see childEnv): its own configuration folder
// (CLOUDSDK_CONFIG, a new temp folder for each run of the tool, deleted at the end), no prompts, no usage reporting, no
// survey, no update check. Every command is written to the log, never its secret output.

// Gcloud runs gcloud commands.
type Gcloud struct {
	Exe    string   // the program to start (the bundled python.exe; a test binary in tests)
	Prefix []string // arguments before the gcloud arguments (-S <root>\lib\gcloud.py)
	Root   string   // the gcloud folder (google-cloud-sdk)
	Config string   // CLOUDSDK_CONFIG: the private configuration folder of this run
	Log    *Log
	// Browser is the BROWSER value for gcloud auth login (Python's webbrowser reads it), "" for the default browser.
	Browser string
	// ExtraEnv is added to the environment (tests).
	ExtraEnv []string
	// Console gets the stderr of commands that run with Show (the sign-in): gcloud prints the sign-in address there.
	Console io.Writer
}

// RunOpt changes one run.
type RunOpt struct {
	Secret  bool          // stdout is secret (a key, a token): it is never logged or shown
	Show    bool          // copy stderr to the console while the command runs (the sign-in)
	Env     []string      // more environment for this run only (for example the key file for the key check)
	Note    string        // added to the log line instead of the Env values (for example "with the key file")
	Timeout time.Duration // 0 = no limit beyond ctx
	Stdin   io.Reader
}

// GcloudError is a failed gcloud command. Its text is the error that gcloud printed, so the table of known problems
// (problems.go) can find it.
type GcloudError struct {
	Cmd    string
	Code   int
	Stderr string
}

func (e *GcloudError) Error() string {
	msg := gcloudMessage(e.Stderr)
	if msg == "" {
		msg = fmt.Sprintf("it stopped with exit code %d", e.Code)
	}
	return e.Cmd + ": " + msg
}

// gcloudMessage keeps the ERROR lines of gcloud's stderr (and the lines after the first one), without the progress text.
func gcloudMessage(stderr string) string {
	s := strings.ReplaceAll(stderr, "\r\n", "\n")
	if i := strings.Index(s, "ERROR:"); i >= 0 {
		s = s[i:]
	}
	s = strings.TrimSpace(s)
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 900 {
		s = s[:900] + "..."
	}
	return Scrub(s)
}

// DisplayCmd is the command as the person and the log see it: "gcloud " and the arguments, quoted where needed.
func DisplayCmd(args []string) string {
	var b strings.Builder
	b.WriteString("gcloud")
	for _, a := range args {
		b.WriteByte(' ')
		if a == "" || strings.ContainsAny(a, " \t\"") {
			b.WriteString(strconv.Quote(a))
		} else {
			b.WriteString(a)
		}
	}
	return b.String()
}

// NewGcloud returns the runner for the gcloud folder root, with the configuration folder cfg.
func NewGcloud(root, cfg string, log *Log) *Gcloud {
	return &Gcloud{
		Exe:    filepath.Join(root, "platform", "bundledpython", "python.exe"),
		Prefix: []string{"-S", filepath.Join(root, "lib", "gcloud.py")},
		Root:   root, Config: cfg, Log: log,
	}
}

// childEnvKeep is the allow list of variables that gcloud gets from this process. Everything else (an old
// CLOUDSDK_*, PYTHONHOME, PYTHONPATH, GOOGLE_APPLICATION_CREDENTIALS of the PC) stays out.
var childEnvKeep = []string{
	"SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "COMSPEC", "PATHEXT", "PROGRAMDATA", "PROGRAMFILES", "PROGRAMFILES(X86)",
	"PROGRAMW6432", "COMMONPROGRAMFILES", "COMMONPROGRAMFILES(X86)", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "USERNAME",
	"USERDOMAIN", "COMPUTERNAME", "APPDATA", "LOCALAPPDATA", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE",
	"PROCESSOR_IDENTIFIER", "OS", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
}

// childEnv is the whole environment of a gcloud run.
func (g *Gcloud) childEnv(extra []string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		for _, keep := range childEnvKeep {
			if strings.EqualFold(k, keep) {
				env = append(env, kv)
				break
			}
		}
	}
	sysRoot := os.Getenv("SYSTEMROOT")
	path := filepath.Join(g.Root, "bin", "sdk")
	if sysRoot != "" {
		path += ";" + filepath.Join(sysRoot, "System32") + ";" + sysRoot + ";" + filepath.Join(sysRoot, "System32", "Wbem")
	}
	tmp := filepath.Join(g.Config, "tmp")
	env = append(env,
		"PATH="+path,
		"TEMP="+tmp, "TMP="+tmp,
		"CLOUDSDK_CONFIG="+g.Config,
		"CLOUDSDK_PYTHON="+g.Exe,
		"CLOUDSDK_CORE_DISABLE_PROMPTS=1",
		"CLOUDSDK_CORE_DISABLE_USAGE_REPORTING=true",
		"CLOUDSDK_SURVEY_DISABLE_PROMPTS=true",
		"CLOUDSDK_COMPONENT_MANAGER_DISABLE_UPDATE_CHECK=true",
		"CLOUDSDK_CORE_CHECK_GCE_METADATA=false",
		"CLOUDSDK_CORE_SHOW_STRUCTURED_LOGS=never",
		"PYTHONPYCACHEPREFIX="+filepath.Join(g.Config, "pycache"), // never write .pyc files into the kit
		"PYTHONIOENCODING=utf-8",
		"PYTHONUTF8=1",
	)
	if g.Browser != "" {
		env = append(env, "BROWSER="+g.Browser)
	}
	env = append(env, g.ExtraEnv...)
	return append(env, extra...)
}

// Run runs one gcloud command and returns its stdout. A failure is a *GcloudError.
func (g *Gcloud) Run(ctx context.Context, args []string, o RunOpt) ([]byte, error) {
	cmdText := DisplayCmd(args)
	if o.Note != "" {
		cmdText += "   (" + o.Note + ")"
	}
	if err := os.MkdirAll(filepath.Join(g.Config, "tmp"), 0o700); err != nil {
		return nil, err
	}
	if o.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.Timeout)
		defer cancel()
	}
	all := append(append([]string{}, g.Prefix...), args...)
	cmd := exec.CommandContext(ctx, g.Exe, all...)
	cmd.Env = g.childEnv(o.Env)
	cmd.Dir = g.Config
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	if o.Show && g.Console != nil {
		cmd.Stderr = io.MultiWriter(&stderr, g.Console)
	} else {
		cmd.Stderr = &stderr
	}
	if o.Stdin != nil {
		cmd.Stdin = o.Stdin
	}
	start := time.Now()
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	g.Log.Cmd(cmdText, code, time.Since(start), stderr.String(), err != nil)
	if err != nil {
		if ctx.Err() != nil && code != 0 {
			return nil, &GcloudError{Cmd: cmdText, Code: code, Stderr: "stopped: " + ctx.Err().Error()}
		}
		if code == -1 {
			return nil, fmt.Errorf("%s: gcloud could not start: %v", cmdText, err)
		}
		return nil, &GcloudError{Cmd: cmdText, Code: code, Stderr: stderr.String()}
	}
	return stdout.Bytes(), nil
}

// ---- the log ----

// LogFile is the log of a run, next to the key file (the kit folder). It has the gcloud commands and their results, no
// secrets. It names the client's project and e-mail addresses, so CLEAN UP.cmd deletes it.
const LogFile = "AAM Cloud Setup.log"

// Log writes lines with the time. A nil *Log writes nothing.
type Log struct {
	mu sync.Mutex
	w  io.Writer
	c  io.Closer
}

// OpenLog appends to the log file in dir.
func OpenLog(dir string) (*Log, error) {
	f, err := os.OpenFile(filepath.Join(dir, LogFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return &Log{w: f, c: f}, nil
}

// NewLog writes to w (tests).
func NewLog(w io.Writer) *Log { return &Log{w: w} }

func (l *Log) Close() {
	if l != nil && l.c != nil {
		_ = l.c.Close()
	}
}

// Printf writes one scrubbed line.
func (l *Log) Printf(format string, a ...any) {
	if l == nil || l.w == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.w, "%s %s\r\n", time.Now().Format("2006-01-02 15:04:05"), Scrub(fmt.Sprintf(format, a...)))
}

// Cmd logs a gcloud command with its result. stderr is logged only when the command failed (cut, scrubbed).
func (l *Log) Cmd(cmd string, code int, d time.Duration, stderr string, failed bool) {
	if !failed {
		l.Printf("OK     %s   [%.1fs]", cmd, d.Seconds())
		return
	}
	l.Printf("FAILED %s   [exit %d, %.1fs] %s", cmd, code, d.Seconds(), gcloudMessage(stderr))
}

// Scrub removes anything that looks like a secret: OAuth tokens (ya29., 1//), private keys, "private_key" values,
// client secrets. It is the last guard: the tool never passes a secret to the log or to the screen in the first place.
func Scrub(s string) string {
	for _, r := range scrubRes {
		s = r.re.ReplaceAllString(s, r.with)
	}
	return s
}

var scrubRes = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(-----END [A-Z ]*PRIVATE KEY-----|$)`), "[private key removed]"},
	{regexp.MustCompile(`"private_key"\s*:\s*"[^"]*"`), `"private_key": "[removed]"`},
	{regexp.MustCompile(`ya29\.[0-9A-Za-z_\-\.]+`), "[token removed]"},
	{regexp.MustCompile(`1//[0-9A-Za-z_\-]{10,}`), "[token removed]"},
	{regexp.MustCompile(`GOCSPX-[0-9A-Za-z_\-]+`), "[secret removed]"},
	{regexp.MustCompile(`(?i)(access_token|refresh_token|id_token|client_secret)("?\s*[:=]\s*"?)[^"\s&,}]+`), "$1$2[removed]"},
}
