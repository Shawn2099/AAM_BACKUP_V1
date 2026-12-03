// Package restore implements `aam restore` (spec 23): numbered prompts choose the backup (cloud or
// NAS), the financial year, the folder and the point in time; rclone then copies it into a new empty
// folder. Nothing is ever overwritten and nothing in the backup is changed.
package restore

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/cloud"
	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/core/fy"
	"aam/internal/core/target"
	"aam/internal/lab"
	"aam/internal/nas"
	"aam/internal/paths"
	"aam/internal/rclone"
	"aam/internal/secrets"
	"aam/internal/winsys"
)

// Exit codes (spec 23 s3).
const (
	exitOK          = 0
	exitFail        = 1
	exitNotElevated = 3
)

const (
	defaultRestoreRoot  = `C:\Restored` // production default, spec 03 s8
	stampLayout         = "20060102-150405"
	restoreLogSuffix    = ".restore-log"
	maxInvalid          = 5              // invalid answers per prompt before exit 1 (spec 23 s5)
	maxErrorsShown      = 10             // final-attempt rclone errors printed (spec 23 s6.10)
	minFreeRuntimeBytes = int64(1) << 30 // MinFreeRuntimeBytes = 1 GiB (spec 03 s9)
	stepRestoreList     = "restore_list" // PROPOSED row 16, spec 23 s15
	stepSize            = "size"         // rclone row 4
	stepRestore         = "restore"      // rclone row 15
	modeWholeDrive      = "whole_drive"  // source.mode
	noticeCloudFull     = "Cloud restores the newest copy of each file. For an older version, use the Google Cloud Console (see the runbook gcs-noncurrent-restore.md) or call support."
	mismatchMessage     = "Backup tool version mismatch (AAM-TOOL-01)."
	nasOffMessage       = "The NAS is off or not reachable. Switch it on, or restore from the cloud."
	liveDataMessage     = "Never restore into the live data."
	notDriveMessage     = "Type a folder on this computer, such as D:\\Restore\\Jan. Network paths are not allowed."
	notEmptyMessage     = "That folder is not empty. Choose an empty folder or a new one."
	notFoundMessage     = "That folder is not in the backup. Try again."
	protectMessage      = "Could not protect the restore folder."
	createMessage       = "Could not create the restore folder."
	versionsNote        = "A versions folder holds only the files that the backup at that time replaced or deleted, as they were before. It is not a full copy."
	noFYMessage         = "No financial-year folders were found in the backup."
	nothingMessage      = "Nothing was restored."
	noPermsNotice       = "Permissions of this folder were not changed."
	elevateMessage      = "Restore needs administrator rights. Press Enter and allow the Windows prompt."
	elevateFailMessage  = "The administrator prompt was declined or could not be started. Nothing was restored."
	versionTimeLayout   = "2 Jan 2006 15:04"
)

// WinOps is the winsys subset restore uses (spec 23 s3; names from spec 21 s3).
type WinOps interface {
	winsys.WNet
	winsys.Ports
	IsElevated() bool
	RunElevated(exe string, args []string) error
	DiskFreeBytes(path string) (int64, error)
	ApplyACL(ctx context.Context, argvs [][]string) error
	AccountSID(account string) (string, error)
	CurrentUser() string
	NotifyConsoleClose(fn func()) (stop func())
}

// Env is the restore input (23 s3). RestoreRoot is a test seam: "" means the production default C:\Restored (03 s8).
type Env struct {
	In          io.Reader
	Out         io.Writer
	Paths       paths.Paths
	Config      *config.Config
	Secrets     *secrets.Store
	Tool        *rclone.Tool
	Now         func() time.Time
	Log         *slog.Logger
	Win         WinOps
	RestoreRoot string
}

// hostWin is the production WinOps: the winsys surfaces on this computer.
type hostWin struct {
	winsys.RealWNet
	winsys.RealPorts
}

var _ WinOps = hostWin{}

// NewWinOps returns the production WinOps for the cli.
func NewWinOps() WinOps { return hostWin{} }

func (hostWin) IsElevated() bool                                 { return winsys.IsElevated() }
func (hostWin) RunElevated(exe string, args []string) error      { return winsys.RunElevated(exe, args) }
func (hostWin) DiskFreeBytes(p string) (int64, error)            { return winsys.DiskFreeBytes(p) }
func (hostWin) ApplyACL(ctx context.Context, a [][]string) error { return winsys.ApplyACL(ctx, a) }
func (hostWin) AccountSID(account string) (string, error)        { return winsys.AccountSID(account) }
func (hostWin) CurrentUser() string                              { return winsys.CurrentUser() }
func (hostWin) NotifyConsoleClose(fn func()) (stop func())       { return winsys.NotifyConsoleClose(fn) }

// Sentinel errors. errAbort means the reason is already printed; errQuit and errTooMany are printed by Run.
var (
	errQuit     = errors.New("restore: quit")
	errTooMany  = errors.New("restore: too many invalid answers")
	errAbort    = errors.New("restore: aborted")
	errNotFound = errors.New("restore: path not found")
	errProtect  = errors.New("restore: could not protect folder")
)

var driveRe = regexp.MustCompile(`^[A-Za-z]:\\`)

// entry is one lsjson item of restore_list.
type entry struct {
	Name  string `json:"Name"`
	IsDir bool   `json:"IsDir"`
}

// session holds the state of one restore run.
type session struct {
	ctx         context.Context
	e           Env
	in          *bufio.Reader
	out         io.Writer
	log         *slog.Logger
	cfg         *config.Config
	mode        string
	stamp       string
	restoreRoot string
	logDir      string // session folder <RestoreRoot>\<stamp>.restore-log for listings and the version check

	kind  rclone.Kind
	label string
	tgt   interface {
		Root() string
		Remote(target.Pass) string
	}
	nasMu        sync.Mutex
	nasT         *nas.SMB
	nasConnected bool
	env          []string
	redact       []string
	cleanupOnce  sync.Once

	fy       string // the canonical year (FYyy-yy) of the chosen folder; "" in whole-drive mode
	fyFolder string // the year's folder at the destination as named there (P117, FY-3)
	base     string // remote (cloud) or UNC folder (NAS) that rclone copies from, before the chosen folder
	folder   string // chosen folder relative to base; "" = everything
	copied   bool   // copy step reached (for the result log line)
}

// Run is the restore entry point (23 s3). It returns exit 0 when restored (or when the elevated copy was started),
// 3 when elevation was declined or failed, and 1 otherwise.
func Run(ctx context.Context, e Env) int {
	if e.Out == nil {
		e.Out = io.Discard
	}
	if e.Log == nil {
		e.Log = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	if e.Now == nil {
		e.Now = time.Now
	}
	if e.RestoreRoot == "" {
		e.RestoreRoot = defaultRestoreRoot
	}
	if e.Win == nil {
		fmt.Fprintln(e.Out, "Restore is not set up correctly.")
		return exitFail
	}
	in := e.In
	if in == nil {
		in = strings.NewReader("") // no input: readLine reads it as "q", so nothing blocks
	}
	// A standard user may have no readable config.toml (Config nil). Elevate first; the elevated copy
	// loads the config itself. Only the elevated run needs Config and Tool.
	if !e.Win.IsElevated() {
		s := &session{e: e, in: bufio.NewReader(in), out: e.Out, log: e.Log}
		return s.elevate()
	}
	if e.Tool == nil || e.Config == nil {
		fmt.Fprintln(e.Out, "Restore is not set up correctly.")
		return exitFail
	}
	now := e.Now().In(buildinfo.IST())
	s := &session{
		e:           e,
		in:          bufio.NewReader(in),
		out:         e.Out,
		log:         e.Log,
		cfg:         e.Config,
		mode:        e.Config.Source.Mode,
		stamp:       now.Format(stampLayout),
		restoreRoot: e.RestoreRoot,
	}
	s.logDir = filepath.Join(s.restoreRoot, s.stamp) + restoreLogSuffix

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.ctx = runCtx
	// Ctrl+C, console close, logoff and shutdown cancel the copy and disconnect the NAS once (spec 23 s6.9).
	stop := e.Win.NotifyConsoleClose(func() {
		cancel()
		s.cleanup()
	})
	defer stop()
	defer s.cleanup()

	err := s.run()
	code := exitOK
	switch {
	case err == nil:
	case errors.Is(err, errQuit):
		fmt.Fprintln(s.out, nothingMessage)
		code = exitFail
	case errors.Is(err, errTooMany):
		fmt.Fprintln(s.out, "Too many wrong answers. "+nothingMessage)
		code = exitFail
	default:
		code = exitFail
	}
	if s.copied {
		s.log.Info("restore", applog.KeyEvent, "restore", "target", s.label, "fy", s.fy,
			"folder", s.folder, "exit", code)
	}
	return code
}

// elevatedArgs is the command line of the elevated copy: "restore", and in a lab build with a lab file the
// lab file first ("--lab-file <path> restore"), because the copy UAC starts does not get this process's
// environment and must not fall back to the production install.
func elevatedArgs() []string {
	if ls := lab.Active(); ls != nil {
		return append(append([]string(nil), ls.TaskArgs...), "restore")
	}
	return []string{"restore"}
}

// elevate asks for Enter, then starts a new elevated restore (spec 23 s6.1).
func (s *session) elevate() int {
	fmt.Fprintln(s.out, elevateMessage)
	if strings.EqualFold(s.readLine(), "q") {
		fmt.Fprintln(s.out, nothingMessage)
		return exitFail
	}
	exe, err := os.Executable()
	if err == nil {
		err = s.e.Win.RunElevated(exe, elevatedArgs())
	}
	if err != nil {
		fmt.Fprintln(s.out, elevateFailMessage)
		return exitNotElevated
	}
	return exitOK
}

// run is the prompt sequence of spec 23 s5 after elevation.
func (s *session) run() error {
	if err := s.makeFolder(s.logDir); err != nil {
		s.printFolderError(err)
		return errAbort
	}
	if err := s.checkVersion(); err != nil {
		return err
	}
	if err := s.chooseTarget(); err != nil {
		return err
	}
	yearFolder, canon, err := s.chooseFY()
	if err != nil {
		return err
	}
	s.fy, s.fyFolder = canon, yearFolder
	base, err := s.choosePoint()
	if err != nil {
		return err
	}
	s.base = base
	folder, err := s.chooseFolder()
	if err != nil {
		return err
	}
	s.folder = folder

	src := restoreSource(s.base, s.folder)
	size, err := s.measure(src)
	if err != nil {
		return err
	}

	dest, existed, err := s.chooseDest()
	if err != nil {
		return err
	}
	if err := s.checkFreeSpace(dest, size.Bytes); err != nil {
		return err
	}
	if err := s.confirm(size, dest); err != nil {
		return err
	}
	if existed {
		fmt.Fprintln(s.out, noPermsNotice)
	} else if err := s.makeFolder(dest); err != nil {
		s.printFolderError(err)
		return errAbort
	}
	copyLog := dest + restoreLogSuffix
	if err := s.makeFolder(copyLog); err != nil {
		s.printFolderError(err)
		return errAbort
	}
	return s.copy(dest, copyLog, size)
}

// checkVersion runs the rclone version check (spec 23 s6.2, row 1).
func (s *session) checkVersion() error {
	_, fault := s.e.Tool.CheckVersion(s.ctx, s.logDir)
	switch fault {
	case "":
		return nil
	case "AAM-TOOL-01":
		fmt.Fprintln(s.out, mismatchMessage)
	default:
		fmt.Fprintf(s.out, "The backup tool could not run (%s).\n", fault)
	}
	return errAbort
}

// chooseTarget asks for cloud or NAS; cloud without a prompt when [nas] is absent (spec 23 s6.3).
func (s *session) chooseTarget() error {
	if s.cfg.NAS == nil {
		return s.useCloud()
	}
	fmt.Fprintln(s.out, "Where is the backup?")
	fmt.Fprintln(s.out, "  1) Online backup (Google Cloud)")
	fmt.Fprintln(s.out, "  2) Office NAS")
	ans, err := s.ask("Type 1 or 2 (q to quit): ", func(in string) (bool, error) {
		return in == "1" || in == "2", nil
	})
	if err != nil {
		return err
	}
	if ans == "2" {
		return s.useNAS()
	}
	return s.useCloud()
}

func (s *session) useCloud() error {
	var sg cloud.SecretGetter
	if s.e.Secrets != nil {
		sg = s.e.Secrets
	}
	o := cloud.Options{
		Bucket:     s.cfg.Cloud.Bucket,
		Prefix:     s.cfg.Cloud.Prefix,
		SourceMode: s.mode,
		Secrets:    sg,
		Log:        s.log,
	}
	var g target.Target = cloud.New(o)
	if ls := lab.Active(); ls != nil && ls.CloudRoot != "" {
		// Lab build with the bucket stand-in (lab key cloud_root): restore reads the stand-in, never the real bucket.
		l, err := cloud.NewLocal(ls.CloudRoot, o)
		if err != nil {
			s.printFault(err)
			return errAbort
		}
		g = l
	}
	if err := g.Prepare(s.ctx, s.log, target.PrepareOptions{}); err != nil {
		s.printFault(err)
		return errAbort
	}
	s.tgt = g
	s.kind = rclone.KindGCS
	s.label = "Google Cloud"
	s.env = g.Env()
	s.redact = g.RedactValues()
	return nil
}

// useNAS connects the share without waking the NAS (spec 23 s6.5). The disconnect runs in cleanup.
func (s *session) useNAS() error {
	var sg nas.SecretGetter
	if s.e.Secrets != nil {
		sg = s.e.Secrets
	}
	n, err := nas.New(nas.Options{
		Path:       s.cfg.NAS.Path,
		Username:   s.cfg.NAS.Username,
		SourceMode: s.mode,
		Deps: nas.Deps{
			Now: s.e.Now,
			Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return s.e.Win.Dial(ctx, network, addr)
			},
			WNet:     s.e.Win,
			DiskFree: s.e.Win.DiskFreeBytes,
			Secrets:  sg,
			Log:      s.log,
		},
	})
	if err != nil {
		fmt.Fprintln(s.out, "The NAS path in the settings is not valid.")
		return errAbort
	}
	if err := n.Prepare(s.ctx, s.log, target.PrepareOptions{NoWake: true}); err != nil {
		s.printFault(err)
		return errAbort
	}
	s.nasMu.Lock()
	s.nasT = n
	s.nasConnected = true
	s.nasMu.Unlock()
	s.tgt = n
	s.kind = rclone.KindSMB
	s.label = "Office NAS"
	s.env = nil
	s.redact = n.RedactValues()
	return nil
}

// chooseFY lists the FY folders at the target root, newest first (spec 23 s6.4). whole_drive skips it.
//
// The year folders at the destination are named as at the source when they were first backed up (FY-3, P117),
// so every name that matches a year in a small variation (fy.MatchFolder) is offered as it is. It returns the
// chosen folder and its canonical year.
func (s *session) chooseFY() (string, string, error) {
	if s.mode != nas.ModeFY {
		return "", "", nil
	}
	items, err := s.listDirs(s.tgt.Root())
	if errors.Is(err, errNotFound) {
		items, err = nil, nil
	}
	if err != nil {
		return "", "", err
	}
	type choice struct {
		name  string
		canon string
		start int
	}
	var fys []choice
	for _, it := range items {
		if !it.IsDir {
			continue
		}
		if f, ok := fy.MatchFolder(it.Name); ok {
			fys = append(fys, choice{name: it.Name, canon: f.Name(), start: f.StartYear})
		}
	}
	sort.Slice(fys, func(i, j int) bool {
		if fys[i].start != fys[j].start {
			return fys[i].start > fys[j].start
		}
		return fys[i].name < fys[j].name
	})
	if len(fys) == 0 {
		fmt.Fprintln(s.out, noFYMessage)
		return "", "", errAbort
	}
	fmt.Fprintln(s.out, "Which financial year?")
	for i, c := range fys {
		fmt.Fprintf(s.out, "  %d) %s\n", i+1, c.name)
	}
	ans, err := s.ask(fmt.Sprintf("Type 1-%d (q to quit): ", len(fys)), func(in string) (bool, error) {
		n, perr := strconv.Atoi(in)
		return perr == nil && n >= 1 && n <= len(fys), nil
	})
	if err != nil {
		return "", "", err
	}
	n, _ := strconv.Atoi(ans)
	return fys[n-1].name, fys[n-1].canon, nil
}

// choosePoint returns the base to copy from: the latest mirror, or a NAS _versions folder (spec 23 s6.5).
func (s *session) choosePoint() (string, error) {
	latest := s.tgt.Remote(target.Pass{FY: s.fy, Folder: s.fyFolder})
	if s.kind == rclone.KindGCS {
		fmt.Fprintln(s.out, noticeCloudFull)
		return latest, nil
	}
	versionsRoot := nas.VersionsRoot(s.cfg.NAS.Path, s.mode)
	items, err := s.listDirs(versionsRoot)
	if errors.Is(err, errNotFound) {
		items, err = nil, nil
	}
	if err != nil {
		return "", err
	}
	type version struct {
		name string
		at   time.Time
	}
	var vs []version
	for _, it := range items {
		at, ok := nas.ParseStamp(it.Name, s.mode)
		if !ok {
			continue
		}
		if s.mode == nas.ModeFY && !strings.HasSuffix(it.Name, "_"+s.fy) {
			continue
		}
		vs = append(vs, version{name: it.Name, at: at})
	}
	sort.Slice(vs, func(i, j int) bool { return vs[i].at.After(vs[j].at) })
	fmt.Fprintln(s.out, "Which copy?")
	fmt.Fprintln(s.out, versionsNote)
	fmt.Fprintln(s.out, "  1) Latest copy (the mirror)")
	for i, v := range vs {
		fmt.Fprintf(s.out, "  %d) %s\n", i+2, v.at.Format(versionTimeLayout))
	}
	ans, err := s.ask(fmt.Sprintf("Type 1-%d (q to quit): ", len(vs)+1), func(in string) (bool, error) {
		n, perr := strconv.Atoi(in)
		return perr == nil && n >= 1 && n <= len(vs)+1, nil
	})
	if err != nil {
		return "", err
	}
	n, _ := strconv.Atoi(ans)
	if n == 1 {
		return latest, nil
	}
	return versionsRoot + `\` + vs[n-2].name, nil
}

// chooseFolder lists the sub-folders of base: 0 everything, a number, or p to type a path (spec 23 s6.6).
func (s *session) chooseFolder() (string, error) {
	items, err := s.listDirs(s.base)
	if errors.Is(err, errNotFound) {
		items, err = nil, nil
	}
	if err != nil {
		return "", err
	}
	sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) })
	fmt.Fprintln(s.out, "Which folder?")
	fmt.Fprintln(s.out, "  0) Everything")
	for i, it := range items {
		fmt.Fprintf(s.out, "  %d) %s\n", i+1, it.Name)
	}
	fmt.Fprintln(s.out, "  p) Type a path")
	ans, err := s.ask("Type a number, or p (q to quit): ", func(in string) (bool, error) {
		if in == "0" || in == "p" {
			return true, nil
		}
		n, perr := strconv.Atoi(in)
		return perr == nil && n >= 1 && n <= len(items), nil
	})
	if err != nil {
		return "", err
	}
	switch ans {
	case "0":
		return "", nil
	case "p":
		return s.typePath()
	}
	n, _ := strconv.Atoi(ans)
	return items[n-1].Name, nil
}

// typePath asks for a relative path inside the backup and checks that it exists (spec 23 s6.6, RST-008/009).
func (s *session) typePath() (string, error) {
	var folder string
	_, err := s.ask(`Type the folder path inside the backup, such as Clients\A (q to quit): `, func(in string) (bool, error) {
		rel, reason := validRelPath(in)
		if reason != "" {
			fmt.Fprintln(s.out, reason)
			return false, nil
		}
		_, lerr := s.listDirs(restoreSource(s.base, rel))
		if errors.Is(lerr, errNotFound) {
			fmt.Fprintln(s.out, notFoundMessage)
			return false, nil
		}
		if lerr != nil {
			return false, lerr
		}
		folder = rel
		return true, nil
	})
	return folder, err
}

// validRelPath enforces spec 23 s6.6: relative, no ".." or ":", no leading separator, no control characters.
func validRelPath(in string) (string, string) {
	if in == "" {
		return "", `Type a folder path such as Clients\A.`
	}
	if strings.HasPrefix(in, `\`) || strings.HasPrefix(in, "/") {
		return "", "The path must be relative to the backup, with no leading slash."
	}
	if strings.Contains(in, ":") {
		return "", "The path must not contain a colon."
	}
	for _, r := range in {
		if r < 0x20 || r == 0x7f {
			return "", "The path contains a control character."
		}
	}
	rel := strings.TrimRight(strings.ReplaceAll(in, "/", `\`), `\`)
	for _, seg := range strings.Split(rel, `\`) {
		if seg == "" || seg == "." || seg == ".." {
			return "", `The path must not contain empty, "." or ".." parts.`
		}
	}
	return rel, ""
}

// chooseDest asks for the destination folder (spec 23 s6.7). Enter takes RestoreRoot\<stamp>.
func (s *session) chooseDest() (string, bool, error) {
	defDest := filepath.Join(s.restoreRoot, s.stamp)
	var chosen string
	var existed bool
	_, err := s.ask(fmt.Sprintf("Where should the files go? Press Enter for %s, or type a folder (q to quit): ", defDest),
		func(in string) (bool, error) {
			dest := defDest
			if in != "" {
				dest = in
			}
			reason, ex, err := s.checkDest(dest)
			if err != nil {
				return false, err
			}
			if reason != "" {
				fmt.Fprintln(s.out, reason)
				return false, nil
			}
			chosen = filepath.Clean(dest)
			existed = ex
			return true, nil
		})
	return chosen, existed, err
}

// checkDest applies the destination rules (spec 23 s6.7). It returns a refusal reason, or "" with whether the folder exists.
func (s *session) checkDest(dest string) (string, bool, error) {
	if !driveRe.MatchString(dest) {
		return notDriveMessage, false, nil
	}
	dest = filepath.Clean(dest)
	if s.cfg.Source.Path != "" {
		in, err := within(dest, s.cfg.Source.Path, true)
		if err != nil {
			return "Could not check that folder. Choose another folder.", false, nil
		}
		if in {
			return liveDataMessage, false, nil
		}
	}
	if s.cfg.NAS != nil {
		in, err := insideNASShare(dest, s.cfg.NAS.Path)
		if err != nil {
			return "Could not check that folder. Choose another folder.", false, nil
		}
		if in {
			return liveDataMessage, false, nil
		}
	}
	fi, err := os.Lstat(dest)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "Could not check that folder. Choose another folder.", false, nil
	}
	if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return "Choose a normal folder.", false, nil
	}
	if !fi.IsDir() {
		return "That is a file, not a folder.", false, nil
	}
	entries, err := os.ReadDir(dest)
	if err != nil {
		return "Could not read that folder. Choose another folder.", false, nil
	}
	if len(entries) > 0 {
		return notEmptyMessage, false, nil
	}
	return "", true, nil
}

// measure runs size --json on the source (spec 23 s6.7, row 4).
func (s *session) measure(src string) (rclone.SizeOut, error) {
	args, err := rclone.BuildSize(s.kind, src, s.logDir, s.treeOpts())
	if err != nil {
		fmt.Fprintln(s.out, "Could not measure the backup.")
		return rclone.SizeOut{}, errAbort
	}
	res, err := s.e.Tool.Run(s.ctx, rclone.Request{
		Step: stepSize, Args: args, Env: s.env, RunDir: s.logDir, Limit: rclone.StepLimitSize, Redact: s.redact,
	})
	if err != nil || res.SpawnErr != nil || res.Killed != "" || res.Exit != 0 {
		s.printRcloneError("Could not measure the backup.", res)
		return rclone.SizeOut{}, errAbort
	}
	raw, err := rclone.ReadStdout(res, 1<<20)
	if err != nil {
		fmt.Fprintln(s.out, "Could not measure the backup.")
		return rclone.SizeOut{}, errAbort
	}
	out, err := rclone.ParseSizeJSON(raw)
	if err != nil {
		fmt.Fprintln(s.out, "Could not measure the backup.")
		return rclone.SizeOut{}, errAbort
	}
	return out, nil
}

// checkFreeSpace refuses when free space is below the copy size plus MinFreeRuntimeBytes (spec 23 s6.7).
func (s *session) checkFreeSpace(dest string, bytes int64) error {
	probe := existingAncestor(dest)
	free, err := s.e.Win.DiskFreeBytes(probe)
	if err != nil {
		fmt.Fprintf(s.out, "Could not measure the free space on %s.\n", volumeLabel(dest))
		return errAbort
	}
	need := bytes + minFreeRuntimeBytes
	if free < need {
		fmt.Fprintf(s.out, "Not enough free space on %s: need %s, free %s.\n", volumeLabel(dest), gib(need), gib(free))
		return errAbort
	}
	return nil
}

// confirm asks for the exact word YES (spec 23 s6.8).
func (s *session) confirm(size rclone.SizeOut, dest string) error {
	fmt.Fprintf(s.out, "Copy %d files (%s) from %s to %s? Type YES to start: ", size.Count, gib(size.Bytes), s.label, dest)
	if s.readLine() != "YES" {
		return errQuit
	}
	return nil
}

// copy runs `copy --ignore-existing` into dest (spec 23 s6.9, row 15) and reports the result (s6.10).
func (s *session) copy(dest, copyLog string, size rclone.SizeOut) error {
	args, err := rclone.BuildRestore(s.kind, s.base, s.folder, dest, copyLog, s.treeOpts())
	if err != nil {
		fmt.Fprintln(s.out, "Could not start the copy.")
		return errAbort
	}
	s.copied = true
	res, err := s.e.Tool.Run(s.ctx, rclone.Request{
		Step:          stepRestore,
		Args:          args,
		Env:           s.env,
		RunDir:        copyLog,
		StallWatch:    true,
		NoOutputLimit: time.Duration(s.cfg.Rclone.NoOutputMinutes) * time.Minute,
		Redact:        s.redact,
		Handler:       &progress{out: s.out, total: size.Bytes},
	})
	if err != nil {
		fmt.Fprintln(s.out, "The backup tool could not run.")
		return errAbort
	}
	if s.ctx.Err() != nil || res.Killed == "stop" {
		fmt.Fprintf(s.out, "Stopped. Files copied so far are in %s.\n", dest)
		return errAbort
	}
	if res.SpawnErr != nil {
		fmt.Fprintln(s.out, "The backup tool could not start (AAM-TOOL-03).")
		return errAbort
	}
	if res.Killed == "stall" {
		fmt.Fprintln(s.out, "The backup tool stopped making progress (AAM-TOOL-02).")
		return errAbort
	}
	if res.Exit == 0 && res.Summary.FinalErrorCount == 0 {
		fmt.Fprintf(s.out, "Done. %d files restored to %s.\n", res.Summary.CopiedCount, dest)
		return nil
	}
	shown := 0
	for _, l := range res.Summary.FinalAttemptErrors {
		if shown >= maxErrorsShown {
			break
		}
		fmt.Fprintf(s.out, "  %s: %s\n", l.Object, l.Msg)
		shown++
	}
	fmt.Fprintf(s.out, "Some files were not restored; see %s.\n", copyLog)
	return errAbort
}

// listDirs runs restore_list (PROPOSED row 16) and returns the folders at remote. Exit 3 is errNotFound.
func (s *session) listDirs(remote string) ([]entry, error) {
	args, err := rclone.BuildRestoreList(s.kind, remote, s.logDir)
	if err != nil {
		fmt.Fprintln(s.out, "Could not list the backup.")
		return nil, errAbort
	}
	res, err := s.e.Tool.Run(s.ctx, rclone.Request{
		Step: stepRestoreList, Args: args, Env: s.env, RunDir: s.logDir, Limit: rclone.StepLimitProbe, Redact: s.redact,
	})
	if err != nil || res.SpawnErr != nil || res.Killed != "" {
		fmt.Fprintln(s.out, "The backup tool did not answer. Nothing was restored.")
		return nil, errAbort
	}
	if res.Exit == 3 {
		return nil, errNotFound
	}
	if res.Exit != 0 {
		s.printRcloneError("Could not list the backup.", res)
		return nil, errAbort
	}
	raw, err := rclone.ReadStdout(res, 16<<20)
	if err != nil {
		fmt.Fprintln(s.out, "Could not list the backup.")
		return nil, errAbort
	}
	var items []entry
	if err := json.Unmarshal(raw, &items); err != nil {
		fmt.Fprintln(s.out, "Could not read the list from the backup.")
		return nil, errAbort
	}
	dirs := items[:0]
	for _, it := range items {
		if it.IsDir {
			dirs = append(dirs, it)
		}
	}
	return dirs, nil
}

// ask prints prompt and reads lines until accept returns true. "q" quits (errQuit); maxInvalid rejected
// answers in a row for this prompt give errTooMany. accept prints its own reason for a rejected answer.
func (s *session) ask(prompt string, accept func(string) (bool, error)) (string, error) {
	invalid := 0
	for {
		fmt.Fprint(s.out, prompt)
		line := s.readLine()
		if line == "q" {
			return "", errQuit
		}
		ok, err := accept(line)
		if err != nil {
			return "", err
		}
		if ok {
			return line, nil
		}
		invalid++
		if invalid >= maxInvalid {
			return "", errTooMany
		}
	}
}

// readLine returns the next trimmed line; a read error or end of input reads as "q".
func (s *session) readLine() string {
	line, err := s.in.ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		return "q"
	}
	return strings.TrimSpace(line)
}

// Printing helpers: each prints the operator-facing line for one failure.

func (s *session) printFault(err error) {
	var fe *target.FaultError
	if errors.As(err, &fe) {
		switch fe.Code {
		case faults.CodeNAS01:
			fmt.Fprintln(s.out, nasOffMessage)
		case faults.CodeSYS14:
			fmt.Fprintf(s.out, "Stored passwords cannot be read (%s).\n", fe.Code)
		default:
			fmt.Fprintf(s.out, "The backup target is not ready (%s): %s\n", fe.Code, fe.Detail)
		}
		return
	}
	fmt.Fprintf(s.out, "The backup target is not ready: %v\n", err)
}

func (s *session) printFolderError(err error) {
	if errors.Is(err, errProtect) {
		fmt.Fprintln(s.out, protectMessage)
		return
	}
	fmt.Fprintln(s.out, createMessage)
}

func (s *session) printRcloneError(prefix string, res rclone.Result) {
	first := ""
	if len(res.StderrLines) > 0 {
		first = res.StderrLines[0]
	}
	if first != "" {
		fmt.Fprintf(s.out, "%s %s\n", prefix, first)
		return
	}
	fmt.Fprintln(s.out, prefix)
}

func (s *session) treeOpts() rclone.TreeOpts {
	return rclone.TreeOpts{WholeDrive: s.mode == modeWholeDrive}
}

// cleanup disconnects the NAS share once, whether the run ends normally or by a console event (spec 23 s6.9).
func (s *session) cleanup() {
	s.cleanupOnce.Do(func() {
		s.nasMu.Lock()
		nasT := s.nasT
		connected := s.nasConnected
		s.nasMu.Unlock()
		if nasT == nil || !connected {
			return
		}
		if err := s.e.Win.Cancel(nasT.ShareRoot(), false); err != nil {
			s.log.Warn("restore", applog.KeyEvent, "nas_disconnect", "error", err.Error())
		}
	})
}

// makeFolder creates dir and any missing parents. Each folder this run creates gets the private ACL
// before anything is written into it (spec 23 s6.7). Existing folders are left alone.
func (s *session) makeFolder(dir string) error {
	var missing []string
	for d := filepath.Clean(dir); ; {
		_, err := os.Stat(d)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return err
		}
		missing = append(missing, d)
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	for i := len(missing) - 1; i >= 0; i-- {
		err := os.Mkdir(missing[i], 0o750)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err := s.protect(missing[i]); err != nil {
			return fmt.Errorf("%w: %v", errProtect, err)
		}
	}
	return nil
}

func (s *session) protect(dir string) error {
	sid, err := s.e.Win.AccountSID(s.e.Win.CurrentUser())
	if err != nil {
		return err
	}
	return s.e.Win.ApplyACL(s.ctx, winsys.ACLPrivateDirArgv(dir, sid))
}

// restoreSource is the copy source for base and folder, joined as rclone row 15 does (spec 23 s6.9).
func restoreSource(base, folder string) string {
	if folder == "" {
		return base
	}
	return strings.TrimRight(base, "/") + "/" + strings.ReplaceAll(folder, `\`, "/")
}

// within reports whether child is parent or lies under it. With resolveFS, both paths go through their
// existing ancestors and winsys.ResolveFinalPath (junctions and symlinks followed); the comparison is case-insensitive
// and element by element, so C:\Data2 is not inside C:\Data (spec 23 s6.7).
func within(child, parent string, resolveFS bool) (bool, error) {
	c, err := normalizePath(child, resolveFS)
	if err != nil {
		return false, err
	}
	p, err := normalizePath(parent, resolveFS)
	if err != nil {
		return false, err
	}
	return containedIn(c, p), nil
}

// insideNASShare reports whether dest lies under the configured NAS backup path (spec 23 s6.7). The destination is
// resolved through the file system, so a drive letter mapped to the share (Z: -> \\nas\share) or a junction is seen
// as the share; a destination that does not resolve is an error (fail closed). The NAS path is resolved when the share
// is reachable. When it is not (NAS off, cloud restore), it is compared as written: a folder on this computer cannot
// sit inside an unreachable share, and a drive mapped to that share fails to resolve for the destination above.
func insideNASShare(dest, nasPath string) (bool, error) {
	if strings.TrimSpace(nasPath) == "" {
		return false, nil // no NAS path configured: nothing to be inside of (an empty path would resolve to the working folder)
	}
	d, err := normalizePath(dest, true)
	if err != nil {
		return false, err
	}
	root, err := normalizePath(nasPath, true)
	if err != nil {
		if root, err = normalizePath(nasPath, false); err != nil {
			return false, err
		}
	}
	return containedIn(d, root), nil
}

// containedIn reports whether the normalised path c is p or lies under it; the comparison is element-wise and
// case-insensitive.
func containedIn(c, p string) bool {
	ce, pe := pathElems(c), pathElems(p)
	if len(pe) == 0 || len(ce) < len(pe) {
		return false
	}
	for i := range pe {
		if !strings.EqualFold(ce[i], pe[i]) {
			return false
		}
	}
	return true
}

func normalizePath(p string, resolveFS bool) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(strings.TrimPrefix(abs, `\\?\`))
	if !resolveFS {
		return abs, nil
	}
	cur := abs
	var tail []string
	for {
		_, serr := os.Lstat(cur)
		if serr == nil {
			break
		}
		if !os.IsNotExist(serr) {
			return "", serr
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
	real, err := winsys.ResolveFinalPath(cur)
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{real}, tail...)...), nil
}

func pathElems(p string) []string {
	var out []string
	for _, e := range strings.Split(strings.ReplaceAll(p, "/", `\`), `\`) {
		if e != "" {
			out = append(out, e)
		}
	}
	return out
}

// existingAncestor returns p or its nearest existing parent, for free-space queries.
func existingAncestor(p string) string {
	cur := filepath.Clean(p)
	for {
		if _, err := os.Stat(cur); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return cur
		}
		cur = parent
	}
}

func volumeLabel(p string) string {
	if v := filepath.VolumeName(p); v != "" {
		return v
	}
	return p
}

func gib(n int64) string {
	return fmt.Sprintf("%.2f GiB", float64(n)/float64(int64(1)<<30))
}

// progress prints one line per rclone stats tick (spec 23 s6.9).
type progress struct {
	out   io.Writer
	total int64
}

func (p *progress) Copied(string) {}

func (p *progress) Progress(pr rclone.Progress) {
	fmt.Fprintf(p.out, "Copied %s of %s (%d files)\n", gib(pr.Bytes), gib(p.total), pr.Transfers)
}
