package main

import (
	"archive/zip"
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The Google tools (P310). The kit carries Google's gcloud as ONE file: the pinned zip, unchanged, in the kit folder
// "gcloud". AAM Cloud Setup unpacks it the first time it needs it, into a short folder of its own on this PC:
//
//	%LOCALAPPDATA%\AAMCloudSetup\gcloud-<version>        (normally; writable without admin, never roams)
//	%SystemDrive%\AAMgcloud\gcloud-<version>             (only when the first path is too long, or not writable)
//
// Why a short path: the bundled python.exe of gcloud keeps the old 260-character limit of Windows (long paths are off
// by default on Server 2016), and the deepest gcloud file is about 150 characters below the gcloud folder. Go can write
// such a file, but Python could not read it later. So the folder is chosen by arithmetic: the length of the folder +
// the longest name in the zip must stay within maxToolPath.
//
// Safety: the zip's SHA256 is checked against the pin built into this program first. The unpack goes into a temporary
// sibling folder; a marker file (aam-complete.txt: version, SHA256 of the zip, file count, bytes) is written last, and
// only then is the folder renamed to its final name. A later run uses the folder only if the marker matches the pin,
// the file count and bytes match the marker, and gcloud version says the pinned version; else it deletes the folder and
// unpacks again. A broken or partial unpack is never used.
//
// Locks (kernel file locks, let go when a process ends, also when it is killed): prepare.lock is held exclusive while
// one run checks, unpacks or deletes; use.lock is held shared by every run that uses the tools, so that no run deletes
// the tools under another (a second window waits, then uses the same folder).

const (
	ToolsBaseName  = "AAMCloudSetup" // %LOCALAPPDATA%\AAMCloudSetup
	ToolsFallback  = "AAMgcloud"     // %SystemDrive%\AAMgcloud
	toolsMarker    = "aam-complete.txt"
	zipTop         = "google-cloud-sdk/"
	maxToolPath    = 240     // Windows MAX_PATH is 260 with the end; 20 characters to spare
	toolsNeedFree  = 1 << 30 // about 1 GB: 380 MB unpacked plus room
	prepareLockNam = "prepare.lock"
	useLockName    = "use.lock"
	tmpPrefix      = "t-" // a temporary unpack folder
	trashPrefix    = "x-" // a folder that is being deleted
	PrepareText    = "Preparing Google tools (one time, about 1-3 minutes)..."
)

// ZipName is the file name of the pinned zip (the last part of its URL).
func (p Pin) ZipName() string {
	u := p.URL
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	return u[strings.LastIndex(u, "/")+1:]
}

// KitZip is the path of the gcloud zip in the kit: the folder "gcloud" next to AAMCloudSetup.exe.
func KitZip(exeDir string, p Pin) string { return filepath.Join(exeDir, GcloudFolder, p.ZipName()) }

// ToolsFolderName is the name of the unpacked folder.
func ToolsFolderName(p Pin) string { return "gcloud-" + p.Version }

// ActivePin is the built-in pin. In a TEST build only (build tag testseams), AAM_TEST_GCLOUD_SHA256 replaces the SHA256
// (and the size is not checked), so the kit tests can use a small fake zip. A release build ignores it.
func ActivePin() Pin {
	p := GcloudPin()
	if s := strings.ToLower(strings.TrimSpace(testEnv("AAM_TEST_GCLOUD_SHA256"))); s != "" {
		p.SHA256, p.Bytes = s, 0
	}
	return p
}

// DefaultToolBases are the folders where the tools may go, in order.
func DefaultToolBases() []string {
	var b []string
	if la := os.Getenv("LOCALAPPDATA"); la != "" && filepath.IsAbs(la) {
		b = append(b, filepath.Join(la, ToolsBaseName))
	}
	fb := testEnv("AAM_TEST_TOOLS_FALLBACK")
	if fb == "" {
		sd := os.Getenv("SystemDrive")
		if len(sd) != 2 || sd[1] != ':' {
			sd = "C:"
		}
		fb = filepath.Join(sd+`\`, ToolsFallback)
	}
	return append(b, fb)
}

// CheckZip checks the gcloud zip of the kit against the pin: there, the pinned size, the pinned SHA256.
func CheckZip(zipPath string, p Pin) error {
	fi, err := os.Stat(zipPath)
	if err != nil || fi.IsDir() {
		return hint(fmt.Errorf("the Google tools file %s is not there", zipPath), ProblemByKey("gcloud-zip-missing"))
	}
	if p.Bytes > 0 && fi.Size() != p.Bytes {
		return hint(fmt.Errorf("the Google tools file %s has %d bytes, the pinned gcloud %s has %d", zipPath, fi.Size(), p.Version, p.Bytes), ProblemByKey("gcloud-zip-wrong"))
	}
	got, err := sha256File(zipPath)
	if err != nil {
		return hint(fmt.Errorf("the Google tools file %s cannot be read: %v", zipPath, err), ProblemByKey("gcloud-zip-wrong"))
	}
	if !strings.EqualFold(got, p.SHA256) {
		return hint(fmt.Errorf("the Google tools file %s is not the pinned gcloud %s (its SHA256 differs)", zipPath, p.Version), ProblemByKey("gcloud-zip-wrong"))
	}
	return nil
}

// Tools prepares, checks and removes the unpacked Google tools.
type Tools struct {
	Zip     string
	Pin     Pin
	Bases   []string // see DefaultToolBases
	Out     io.Writer
	Log     *Log
	Free    func(path string) (uint64, error) // diskFree
	Version func(root string) (string, error) // RunGcloudVersion
	Wait    time.Duration                     // how long to wait for another window (0 = 15 minutes)
	Retry   time.Duration                     // how long a rename or delete is tried again (0 = 60 seconds)
	Workers int                               // parallel file writers (0 = 4)
	// OnFile is called after each file is written (tests: slow the unpack down, or stop it).
	OnFile func(n int)
}

// NewTools is the Tools of the kit next to this program, with the default folders.
func NewTools(exeDir, toolsDir string, out io.Writer, log *Log) *Tools {
	p := ActivePin()
	t := &Tools{Zip: KitZip(exeDir, p), Pin: p, Bases: DefaultToolBases(), Out: out, Log: log}
	if toolsDir != "" {
		t.Bases = []string{toolsDir}
	}
	return t
}

func (t *Tools) say(f string, a ...any) {
	if t.Out != nil {
		fmt.Fprintf(t.Out, f+"\n", a...)
	}
	t.Log.Printf(f, a...)
}

func (t *Tools) retry() time.Duration {
	if t.Retry > 0 {
		return t.Retry
	}
	return 60 * time.Second
}

// zipInfo is what the unpack needs to know about the zip.
type zipInfo struct {
	files  []*zip.File
	nFiles int
	bytes  int64
	maxRel int
}

func readZipInfo(zr *zip.Reader) (zipInfo, error) {
	var zi zipInfo
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, zipTop) {
			return zi, fmt.Errorf("the zip has %q outside the folder google-cloud-sdk", f.Name)
		}
		rel := strings.TrimPrefix(f.Name, zipTop)
		if rel == "" {
			continue
		}
		if !safeRel(rel) {
			return zi, fmt.Errorf("the zip has a name that is not allowed: %q", f.Name)
		}
		if l := len(strings.TrimSuffix(rel, "/")); l > zi.maxRel {
			zi.maxRel = l
		}
		zi.files = append(zi.files, f)
		if !f.FileInfo().IsDir() {
			zi.nFiles++
			zi.bytes += int64(f.UncompressedSize64)
		}
	}
	if zi.nFiles == 0 {
		return zi, fmt.Errorf("the zip has no files")
	}
	return zi, nil
}

// safeRel refuses a name that could write outside the folder.
func safeRel(rel string) bool {
	if strings.ContainsAny(rel, ":\\") || strings.HasPrefix(rel, "/") {
		return false
	}
	for _, part := range strings.Split(strings.TrimSuffix(rel, "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// chooseBase is the first folder of Bases where the tools fit within maxToolPath and that is writable.
func (t *Tools) chooseBase(maxRel int) (string, error) {
	var why []string
	for _, b := range t.Bases {
		root := filepath.Join(b, ToolsFolderName(t.Pin))
		if n := len(root) + 1 + maxRel; n > maxToolPath {
			why = append(why, fmt.Sprintf("%s: too long (%d characters with the deepest gcloud file, at most %d)", b, n, maxToolPath))
			continue
		}
		if err := os.MkdirAll(b, 0o700); err != nil {
			why = append(why, fmt.Sprintf("%s: cannot be made (%v)", b, err))
			continue
		}
		probe := filepath.Join(b, "write-test.tmp")
		if err := os.WriteFile(probe, []byte("x"), 0o600); err != nil {
			why = append(why, fmt.Sprintf("%s: cannot be written (%v)", b, err))
			continue
		}
		_ = os.Remove(probe)
		return b, nil
	}
	return "", hint(fmt.Errorf("no folder for the Google tools: %s", strings.Join(why, "; ")), ProblemByKey("tools-folder"))
}

// lockWait takes the lock, waiting (with one message) while another window has it.
func (t *Tools) lockWait(ctx context.Context, path string, exclusive bool, msg string) (*fileLock, error) {
	wait := t.Wait
	if wait <= 0 {
		wait = 15 * time.Minute
	}
	end := time.Now().Add(wait)
	said := false
	for {
		l, ok, err := tryLockFile(path, exclusive)
		if err != nil {
			return nil, hint(fmt.Errorf("the lock file %s cannot be opened: %v", path, err), ProblemByKey("tools-unpack"))
		}
		if ok {
			return l, nil
		}
		if !said && msg != "" {
			t.say("%s", msg)
			said = true
		}
		if time.Now().After(end) {
			return nil, hint(errors.New("another AAM Cloud Setup window keeps the Google tools busy"), ProblemByKey("tools-busy"))
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// Marker is aam-complete.txt.
type Marker struct {
	Version, SHA256 string
	Files           int
	Bytes           int64
}

func (m Marker) text() string {
	return fmt.Sprintf("AAM Cloud Setup: this gcloud folder is complete. Do not change it.\r\nversion=%s\r\nsha256=%s\r\nfiles=%d\r\nbytes=%d\r\n", m.Version, m.SHA256, m.Files, m.Bytes)
}

func readMarker(root string) (Marker, error) {
	f, err := os.Open(filepath.Join(root, toolsMarker))
	if err != nil {
		return Marker{}, err
	}
	defer f.Close()
	var m Marker
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok {
			continue
		}
		switch k {
		case "version":
			m.Version = v
		case "sha256":
			m.SHA256 = strings.ToLower(v)
		case "files":
			m.Files, _ = strconv.Atoi(v)
		case "bytes":
			m.Bytes, _ = strconv.ParseInt(v, 10, 64)
		}
	}
	if m.Version == "" || m.SHA256 == "" || m.Files <= 0 {
		return m, fmt.Errorf("the marker %s cannot be read", toolsMarker)
	}
	return m, sc.Err()
}

// countTree counts the files (not the marker) and their bytes.
func countTree(root string) (n int, b int64, err error) {
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || p == filepath.Join(root, toolsMarker) {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		n++
		b += fi.Size()
		return nil
	})
	return
}

// quickCheck says why the folder cannot be used ("" = it is complete). It does not start gcloud.
func (t *Tools) quickCheck(root string) string {
	if _, err := os.Stat(root); err != nil {
		return "not there"
	}
	m, err := readMarker(root)
	if err != nil {
		return "not complete (no marker " + toolsMarker + ")"
	}
	if m.Version != t.Pin.Version || !strings.EqualFold(m.SHA256, t.Pin.SHA256) {
		return fmt.Sprintf("made from another gcloud zip (version %s)", m.Version)
	}
	n, b, err := countTree(root)
	if err != nil {
		return "cannot be read (" + err.Error() + ")"
	}
	if n != m.Files || b != m.Bytes {
		return fmt.Sprintf("not complete (%d files, %d bytes; the marker says %d files, %d bytes)", n, b, m.Files, m.Bytes)
	}
	return ""
}

// Status is the line for -check: is there an unpacked copy, and is it complete? It changes nothing.
func (t *Tools) Status() string {
	for _, b := range t.Bases {
		root := filepath.Join(b, ToolsFolderName(t.Pin))
		if _, err := os.Stat(root); err != nil {
			continue
		}
		if why := t.quickCheck(root); why != "" {
			return fmt.Sprintf("Google tools on this PC: %s is %s. AAM Cloud Setup deletes it and prepares the tools again (about 1-3 minutes).", root, why)
		}
		return fmt.Sprintf("Google tools on this PC: prepared and complete in %s.", root)
	}
	return "Google tools on this PC: not prepared yet. AAM Cloud Setup prepares them the first time (about 1-3 minutes, about 1 GB free space needed)."
}

// Complete finds a complete prepared copy (marker, files and bytes; it does not start gcloud and never unpacks) and
// marks it as in use, so that no other window deletes it meanwhile. CLEAN UP.cmd uses it to cancel a sign-in that a
// closed window left behind. ok=false: there is no complete copy (or it cannot be marked).
func (t *Tools) Complete() (root string, release func(), ok bool) {
	for _, b := range t.Bases {
		r := filepath.Join(b, ToolsFolderName(t.Pin))
		if t.quickCheck(r) != "" {
			continue
		}
		use, got, err := tryLockFile(filepath.Join(b, useLockName), false)
		if err != nil || !got {
			continue
		}
		return r, use.Unlock, true
	}
	return "", nil, false
}

// Prepare checks the zip, then makes sure that a complete unpacked gcloud is there (it unpacks it when needed), and
// returns its folder. The caller holds the tools in use until it calls release (it must, also after an error later).
func (t *Tools) Prepare(ctx context.Context) (root string, release func(), err error) {
	if err := CheckZip(t.Zip, t.Pin); err != nil {
		return "", nil, err
	}
	zr, err := zip.OpenReader(t.Zip)
	if err != nil {
		return "", nil, hint(fmt.Errorf("the Google tools file %s cannot be opened as a zip: %v", t.Zip, err), ProblemByKey("gcloud-zip-wrong"))
	}
	defer zr.Close()
	zi, err := readZipInfo(&zr.Reader)
	if err != nil {
		return "", nil, hint(err, ProblemByKey("gcloud-zip-wrong"))
	}
	base, err := t.chooseBase(zi.maxRel)
	if err != nil {
		return "", nil, err
	}
	root = filepath.Join(base, ToolsFolderName(t.Pin))
	prep, err := t.lockWait(ctx, filepath.Join(base, prepareLockNam), true, "Another AAM Cloud Setup window is preparing the Google tools. Waiting for it ...")
	if err != nil {
		return "", nil, err
	}
	defer prep.Unlock()
	t.cleanLeftovers(base)

	why := t.quickCheck(root)
	if why == "" {
		if v, verr := t.version(root); verr == nil && v == t.Pin.Version {
			t.say("Google tools: ready in %s (gcloud %s).", root, v)
		} else {
			why = fmt.Sprintf("gcloud does not start as version %s (%s)", t.Pin.Version, nz(v, errTextOr(verr)))
		}
	}
	if why != "" {
		if why != "not there" {
			t.say("The Google tools in %s are %s. They are prepared again.", root, why)
			if err := t.invalidate(base, root); err != nil {
				return "", nil, err
			}
		}
		if err := t.unpackInto(ctx, zi, base, root); err != nil {
			return "", nil, err
		}
		v, verr := t.version(root)
		if verr != nil || v != t.Pin.Version {
			_ = t.invalidate(base, root)
			return "", nil, hint(fmt.Errorf("gcloud does not start after the unpack (%s)", nz(v, errTextOr(verr))), ProblemByKey("tools-unpack"))
		}
		t.say("Google tools ready (gcloud %s in %s).", v, root)
	}
	use, ok, err := tryLockFile(filepath.Join(base, useLockName), false)
	if err != nil || !ok {
		return "", nil, hint(fmt.Errorf("the Google tools cannot be marked as in use (%v)", err), ProblemByKey("tools-busy"))
	}
	return root, use.Unlock, nil
}

func errTextOr(err error) string {
	if err == nil {
		return "it said another version"
	}
	return errText(err)
}

func (t *Tools) version(root string) (string, error) {
	if t.Version != nil {
		return t.Version(root)
	}
	return RunGcloudVersion(root)
}

// cleanLeftovers deletes temporary and half-deleted folders of earlier runs (only while prepare.lock is held).
func (t *Tools) cleanLeftovers(base string) {
	es, _ := os.ReadDir(base)
	for _, e := range es {
		if e.IsDir() && (strings.HasPrefix(e.Name(), tmpPrefix) || strings.HasPrefix(e.Name(), trashPrefix)) {
			p := filepath.Join(base, e.Name())
			if err := removeTreeRetry(p, t.retry()); err != nil {
				t.Log.Printf("Google tools: an old folder %s could not be deleted yet: %v", p, err)
			}
		}
	}
}

// invalidate takes a folder out of use: first its marker (so it can never pass as complete), then it is renamed to a
// trash name and deleted. It refuses while another window uses the tools. prepare.lock must be held.
func (t *Tools) invalidate(base, root string) error {
	use, ok, err := tryLockFile(filepath.Join(base, useLockName), true)
	if err != nil {
		return hint(fmt.Errorf("the lock file in %s cannot be opened: %v", base, err), ProblemByKey("tools-unpack"))
	}
	if !ok {
		return hint(fmt.Errorf("the Google tools in %s must be prepared again, but another AAM Cloud Setup window uses them", root), ProblemByKey("tools-busy"))
	}
	defer use.Unlock()
	if err := retryOp(t.retry(), func() error {
		if err := os.Remove(filepath.Join(root, toolsMarker)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}); err != nil {
		return hint(fmt.Errorf("the marker in %s cannot be deleted: %v", root, err), ProblemByKey("tools-unpack"))
	}
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return nil
	}
	trash := filepath.Join(base, fmt.Sprintf("%s%d-%d", trashPrefix, os.Getpid(), time.Now().UnixNano()%1e6))
	if err := retryOp(t.retry(), func() error { return os.Rename(root, trash) }); err != nil {
		return hint(fmt.Errorf("%s cannot be moved away (a program or an antivirus scan holds a file in it): %v", root, err), ProblemByKey("tools-unpack"))
	}
	if err := removeTreeRetry(trash, t.retry()); err != nil {
		t.Log.Printf("Google tools: %s is deleted at the next run (%v)", trash, err)
	}
	return nil
}

// unpackInto unpacks the zip into a temporary sibling folder, writes the marker last and renames the folder into place.
func (t *Tools) unpackInto(ctx context.Context, zi zipInfo, base, root string) error {
	free := t.Free
	if free == nil {
		free = diskFree
	}
	if f, err := free(base); err == nil && f < toolsNeedFree {
		return hint(fmt.Errorf("only %d MB free on the drive of %s; the Google tools need about 1 GB (%d MB unpacked)", f>>20, base, zi.bytes>>20), ProblemByKey("tools-space"))
	}
	tmp := filepath.Join(base, fmt.Sprintf("%s%d", tmpPrefix, os.Getpid()))
	if err := removeTreeRetry(tmp, t.retry()); err != nil {
		return hint(fmt.Errorf("an old temporary folder %s cannot be deleted: %v", tmp, err), ProblemByKey("tools-unpack"))
	}
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return hint(fmt.Errorf("the folder %s cannot be made: %v", tmp, err), ProblemByKey("tools-unpack"))
	}
	ok := false
	defer func() {
		if !ok {
			_ = removeTreeRetry(tmp, t.retry())
		}
	}()
	start := time.Now()
	n, b, err := t.unpack(ctx, zi, tmp)
	if err != nil {
		if t.Out != nil {
			fmt.Fprintln(t.Out)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if isNoSpace(err) {
			return hint(fmt.Errorf("the disk of %s is full: %v", base, err), ProblemByKey("tools-space"))
		}
		return hint(fmt.Errorf("the unpack of the Google tools stopped: %v", err), ProblemByKey("tools-unpack"))
	}
	if n != zi.nFiles || b != zi.bytes {
		return hint(fmt.Errorf("the unpack wrote %d files (%d bytes), the zip has %d (%d bytes)", n, b, zi.nFiles, zi.bytes), ProblemByKey("tools-unpack"))
	}
	if cn, cb, err := countTree(tmp); err != nil || cn != n || cb != b {
		return hint(fmt.Errorf("the unpacked folder does not have all files (%d of %d; %v)", cn, n, err), ProblemByKey("tools-unpack"))
	}
	m := Marker{Version: t.Pin.Version, SHA256: strings.ToLower(t.Pin.SHA256), Files: n, Bytes: b}
	if err := os.WriteFile(filepath.Join(tmp, toolsMarker), []byte(m.text()), 0o600); err != nil {
		return hint(fmt.Errorf("the marker cannot be written: %v", err), ProblemByKey("tools-unpack"))
	}
	if err := retryOp(t.retry(), func() error { return os.Rename(tmp, root) }); err != nil {
		return hint(fmt.Errorf("the unpacked folder cannot be renamed to %s: %v", root, err), ProblemByKey("tools-unpack"))
	}
	ok = true
	t.Log.Printf("Google tools: unpacked %d files (%d MB) into %s in %.0f s", n, b>>20, root, time.Since(start).Seconds())
	return nil
}

// unpack writes the files of the zip into dest, with a few writers in parallel (an antivirus program scans each new
// file; parallel writers hide most of that wait). It shows the progress in percent.
func (t *Tools) unpack(ctx context.Context, zi zipInfo, dest string) (int, int64, error) {
	// Folders first, in one goroutine.
	for _, f := range zi.files {
		rel := strings.TrimSuffix(strings.TrimPrefix(f.Name, zipTop), "/")
		dir := filepath.Join(dest, filepath.FromSlash(rel))
		if !f.FileInfo().IsDir() {
			dir = filepath.Dir(dir)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return 0, 0, err
		}
	}
	workers := t.Workers
	if workers <= 0 {
		workers = 4
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan *zip.File)
	var (
		done     atomic.Int64
		nFiles   atomic.Int64
		firstErr error
		errOnce  sync.Once
		wg       sync.WaitGroup
	)
	fail := func(err error) { errOnce.Do(func() { firstErr = err; cancel() }) }
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				if ctx.Err() != nil {
					continue
				}
				rel := strings.TrimPrefix(f.Name, zipTop)
				n, err := writeZipFile(f, filepath.Join(dest, filepath.FromSlash(rel)))
				if err != nil {
					fail(fmt.Errorf("%s: %w", rel, err))
					continue
				}
				done.Add(n)
				c := nFiles.Add(1)
				if t.OnFile != nil {
					t.OnFile(int(c))
				}
			}
		}()
	}
	stopShow := make(chan struct{})
	showDone := make(chan struct{})
	go func() {
		defer close(showDone)
		last := -1
		show := func() {
			pct := 100
			if zi.bytes > 0 {
				pct = int(done.Load() * 100 / zi.bytes)
			}
			if pct != last && t.Out != nil {
				fmt.Fprintf(t.Out, "\r%s %d%%", PrepareText, pct)
				last = pct
			}
		}
		for {
			select {
			case <-stopShow:
				show()
				return
			case <-time.After(250 * time.Millisecond):
				show()
			}
		}
	}()
feed:
	for _, f := range zi.files {
		if f.FileInfo().IsDir() {
			continue
		}
		select {
		case jobs <- f:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	close(stopShow)
	<-showDone
	if firstErr == nil && ctx.Err() != nil {
		firstErr = ctx.Err()
	}
	if firstErr == nil && t.Out != nil {
		fmt.Fprintln(t.Out)
	}
	return int(nFiles.Load()), done.Load(), firstErr
}

func writeZipFile(f *zip.File, path string) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, rc) // archive/zip checks the CRC-32 of each file at its end
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return n, err
}

func isNoSpace(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "not enough space") || strings.Contains(s, "no space left") || strings.Contains(s, "disk is full")
}

// Remove deletes the unpacked Google tools from every folder of Bases (AAMCloudSetup.exe -remove-google-tools, CLEAN
// UP.cmd). It refuses while another AAM Cloud Setup window uses them. It deletes only its own names.
func (t *Tools) Remove() ([]string, error) {
	var lines []string
	for _, b := range t.Bases {
		if _, err := os.Stat(b); err != nil {
			continue
		}
		prep, ok, err := tryLockFile(filepath.Join(b, prepareLockNam), true)
		if err != nil {
			return lines, hint(fmt.Errorf("the lock file in %s cannot be opened: %v", b, err), ProblemByKey("tools-unpack"))
		}
		if !ok {
			return lines, hint(fmt.Errorf("another AAM Cloud Setup window is preparing the Google tools in %s", b), ProblemByKey("tools-busy"))
		}
		use, ok, err := tryLockFile(filepath.Join(b, useLockName), true)
		if err != nil || !ok {
			prep.Unlock()
			return lines, hint(fmt.Errorf("another AAM Cloud Setup window uses the Google tools in %s", b), ProblemByKey("tools-busy"))
		}
		var errs []string
		es, _ := os.ReadDir(b)
		for _, e := range es {
			n := e.Name()
			if !e.IsDir() || !(strings.HasPrefix(n, "gcloud-") || strings.HasPrefix(n, tmpPrefix) || strings.HasPrefix(n, trashPrefix)) {
				continue
			}
			p := filepath.Join(b, n)
			if strings.HasPrefix(n, "gcloud-") {
				_ = os.Remove(filepath.Join(p, toolsMarker)) // never half deleted and still "complete"
			}
			if err := removeTreeRetry(p, t.retry()); err != nil {
				errs = append(errs, p+": "+err.Error())
			}
		}
		use.Unlock()
		prep.Unlock()
		if len(errs) > 0 {
			return lines, hint(fmt.Errorf("not everything could be deleted: %s", strings.Join(errs, "; ")), ProblemByKey("tools-unpack"))
		}
		for _, n := range []string{prepareLockNam, useLockName, "write-test.tmp"} {
			_ = os.Remove(filepath.Join(b, n))
		}
		_ = os.Remove(b) // only when empty: a folder given with -tools-dir keeps everything that is not ours
		lines = append(lines, "The Google tools are removed from "+b+". AAM Cloud Setup prepares them again next time (about 1-3 minutes).")
	}
	if len(lines) == 0 {
		lines = append(lines, "No Google tools on this PC: nothing to remove.")
	}
	return lines, nil
}

// retryOp runs op until it works or the time is over (an antivirus scan or a short file lock). Waits grow to 2 s.
func retryOp(total time.Duration, op func() error) error {
	end := time.Now().Add(total)
	wait := 100 * time.Millisecond
	for {
		err := op()
		if err == nil || time.Now().After(end) {
			return err
		}
		time.Sleep(wait)
		if wait < 2*time.Second {
			wait *= 2
		}
	}
}

// removeTreeRetry deletes a folder and everything in it, trying again for a while.
func removeTreeRetry(dir string, total time.Duration) error {
	return retryOp(total, func() error {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			return fmt.Errorf("%s is still there", dir)
		}
		return nil
	})
}
