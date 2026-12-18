package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// A Session is one run of the tool with gcloud: a NEW private configuration folder (CLOUDSDK_CONFIG) in the temp
// folder of the Windows user, the sign-in, and at the end (also after an error, Ctrl+C or a closed window) the clean
// up: gcloud auth revoke --all (the sign-in is cancelled at Google), then the folder is deleted. Nothing stays on the PC.

// SessionPrefix starts the name of every configuration folder, so that a folder left by a killed run is found and
// cleaned up at the next start.
const SessionPrefix = "aam-gcloud-"

type Session struct {
	G       *Gcloud
	Dir     string
	Account string
	once    sync.Once
	closed  []string
	owner   *fileLock // held while the run uses the folder (see markOwner)
}

// NewSession makes the private configuration folder.
func NewSession(root string, log *Log) (*Session, error) {
	dir, err := os.MkdirTemp("", SessionPrefix+"*")
	if err != nil {
		return nil, fmt.Errorf("cannot make the gcloud settings folder in the temp folder: %w", err)
	}
	return &Session{G: NewGcloud(root, dir, log), Dir: dir, owner: markOwner(dir)}, nil
}

// ownerFile holds the process id of the run that uses a gcloud settings folder; ownerLock is a kernel lock that this
// run holds while it uses the folder. So a second Cloud Setup window (or CLEAN UP.cmd) never cleans up a folder that
// is still in use. The lock decides: Windows lets it go when the process ends, also when it is killed, and a process
// id can be used again by another program (then the folder of a killed run would stay "in use" for ever).
const (
	ownerFile = "aam-owner-pid.txt"
	ownerLock = "aam-owner.lock"
)

// markOwner writes the process id and takes the owner lock of the folder. The caller lets go of the lock before it
// deletes the folder.
func markOwner(dir string) *fileLock {
	_ = os.WriteFile(filepath.Join(dir, ownerFile), []byte(strconv.Itoa(os.Getpid())), 0o600)
	l, ok, err := tryLockFile(filepath.Join(dir, ownerLock), true)
	if err != nil || !ok {
		return nil
	}
	return l
}

// claim says whether a folder is free to be cleaned up, and if so, holds its owner lock until release is called (so
// that two windows never clean up the same folder at the same time). A folder with an owner lock is in use while
// another process holds that lock. A folder without the lock file (from an older AAM Cloud Setup) is in use while the
// process of its process id file runs.
func claim(dir string) (release func(), free bool) {
	lp := filepath.Join(dir, ownerLock)
	if _, err := os.Stat(lp); err == nil {
		l, ok, err := tryLockFile(lp, true)
		if err != nil || !ok {
			return nil, false
		}
		return l.Unlock, true
	}
	b, err := os.ReadFile(filepath.Join(dir, ownerFile))
	if err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid != os.Getpid() && processAlive(pid) {
			return nil, false
		}
	}
	return func() {}, true
}

// inUse says whether another run still uses the folder.
func inUse(dir string) bool {
	release, free := claim(dir)
	if free {
		release()
	}
	return !free
}

// Login runs gcloud auth login. gcloud opens the sign-in page itself, with the browser in Gcloud.Browser (a private
// window when Chrome or Edge is there), and prints the address on the console as well.
func (s *Session) Login(ctx context.Context) error {
	if _, err := s.G.Run(ctx, []string{"auth", "login", "--brief"}, RunOpt{Show: true, Timeout: 15 * time.Minute}); err != nil {
		return err
	}
	out, err := s.G.Run(ctx, []string{"config", "get", "account"}, RunOpt{})
	if err != nil {
		return err
	}
	s.Account = strings.TrimSpace(string(out))
	if s.Account == "" {
		return fmt.Errorf("gcloud did not say which Google account signed in")
	}
	return nil
}

// Close revokes the sign-in and deletes the configuration folder. It runs once; later calls return the same lines.
// It uses its own short time limit, not the context of the run (that one is cancelled after Ctrl+C).
func (s *Session) Close() []string {
	s.once.Do(func() {
		s.closed = closeConfig(s.G, s.Dir, s.owner.Unlock)
	})
	return s.closed
}

// RevokeLimit is how long the sign-in may take to be cancelled at Google before the folder is deleted anyway.
// WindowClosing is set when the console window is closed (X): Windows ends the program about 5 seconds later, so the
// folder (with the sign-in) must be deleted before that, even when Google did not answer yet.
var (
	RevokeLimit   = 20 * time.Second
	WindowClosing atomic.Bool
)

func revokeLimit() time.Duration {
	if WindowClosing.Load() {
		return 2500 * time.Millisecond
	}
	return RevokeLimit
}

// closeConfig revokes every sign-in of the configuration folder dir and deletes the folder. unlock lets go of the
// owner lock of the folder (it must be let go before the folder can be deleted).
func closeConfig(g *Gcloud, dir string, unlock func()) []string {
	var lines []string
	ctx, cancel := context.WithTimeout(context.Background(), revokeLimit())
	defer cancel()
	if hasCredentials(dir) {
		if _, err := g.Run(ctx, []string{"auth", "revoke", "--all"}, RunOpt{}); err != nil {
			lines = append(lines, NotRevokedLine(errText(err)))
		} else {
			lines = append(lines, "Signed out: the sign-in is cancelled at Google.")
		}
	}
	if unlock != nil {
		unlock()
	}
	if err := removeAllRetry(dir); err != nil {
		lines = append(lines, "The gcloud settings folder could not be deleted: "+dir+" ("+err.Error()+"). Delete it by hand.")
	} else {
		lines = append(lines, "The gcloud settings folder is deleted. Nothing of the sign-in stays on this PC.")
	}
	g.Log.Printf("Clean up of %s: %s", dir, strings.Join(lines, " "))
	return lines
}

// NotRevokedLine says that the sign-in was deleted from the PC but not cancelled at Google.
func NotRevokedLine(why string) string {
	return "The sign-in could not be cancelled at Google (" + why + "). It is deleted from this PC anyway, so nobody can use it from here. To be sure, the client can remove \"Google Cloud SDK\" at https://myaccount.google.com/permissions."
}

// hasCredentials says whether gcloud keeps a sign-in in the folder (credentials.db, or legacy_credentials).
func hasCredentials(dir string) bool {
	for _, n := range []string{"credentials.db", "access_tokens.db", "legacy_credentials"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			return true
		}
	}
	return false
}

// removeAllRetry deletes the folder. gcloud's database files can stay open for a moment after gcloud ends.
func removeAllRetry(dir string) error {
	var err error
	tries := 10 // 3 s at most
	if WindowClosing.Load() {
		tries = 6 // the revoke (2.5 s) and this must fit in the about 5 s that Windows gives a closed window
	}
	for i := 0; i < tries; i++ {
		if err = os.RemoveAll(dir); err == nil {
			if _, serr := os.Stat(dir); os.IsNotExist(serr) {
				return nil
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	if err == nil {
		err = fmt.Errorf("the folder is still there")
	}
	return err
}

// CleanStaleSessions finds configuration folders of earlier runs that ended without clean up (the PC was turned off,
// the process was killed), revokes their sign-in and deletes them. keep is the folder of this run. newG makes the
// gcloud runner for one configuration folder.
func CleanStaleSessions(newG func(cfg string) *Gcloud, log *Log, keep string) []string {
	var lines []string
	for _, d := range staleSessions(keep) {
		release, free := claim(d)
		if !free {
			continue // another Cloud Setup window that still runs (or one that started a moment ago)
		}
		lines = append(lines, "An earlier run left a gcloud settings folder: "+d+". It is cleaned up now.")
		if newG == nil {
			// No Google tools to cancel the sign-in at Google with: delete it from this PC.
			if hasCredentials(d) {
				lines = append(lines, NotRevokedLine("the Google tools are not on this PC"))
			}
			release()
			if err := removeAllRetry(d); err != nil {
				lines = append(lines, "The gcloud settings folder could not be deleted: "+d+" ("+err.Error()+"). Delete it by hand.")
			} else {
				lines = append(lines, "The gcloud settings folder is deleted. Nothing of the sign-in stays on this PC.")
			}
			log.Printf("Clean up of %s without the Google tools: %s", d, strings.Join(lines, " "))
			continue
		}
		lines = append(lines, closeConfig(newG(d), d, release)...)
	}
	return lines
}

// staleSessions lists the gcloud settings folders in the temp folder, without keep. It does not say whether they are
// in use.
func staleSessions(keep string) []string {
	matches, _ := filepath.Glob(filepath.Join(os.TempDir(), SessionPrefix+"*"))
	var out []string
	for _, d := range matches {
		if SameFolder(d, keep) {
			continue
		}
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			continue
		}
		out = append(out, d)
	}
	return out
}

// CleanSignIns is AAMCloudSetup.exe -clean-sign-ins (CLEAN UP.cmd): it finds the gcloud settings folders of runs that
// ended without their clean up (the window was closed with X before Google answered, the PC was turned off, the
// process was killed), cancels their sign-in at Google with the prepared Google tools when they are on this PC and
// complete (it never unpacks them for this), and deletes the folders. Folders of a window that still runs are kept.
// Exit 0 = nothing of a sign-in is left (except in a window that still runs), 1 = a folder could not be deleted.
func CleanSignIns(t *Tools, out io.Writer) int {
	say := func(s string) { fmt.Fprintln(out, s) }
	stale := staleSessions("")
	var busy int
	for _, d := range stale {
		if inUse(d) {
			busy++
		}
	}
	if len(stale) == busy {
		if busy == 0 {
			say("No sign-in of AAM Cloud Setup is left on this PC.")
		} else {
			say(fmt.Sprintf("%d AAM Cloud Setup window(s) still run: choose Sign out and clean up there.", busy))
		}
		return 0
	}
	var newG func(cfg string) *Gcloud
	if root, release, ok := t.Complete(); ok {
		defer release()
		newG = func(cfg string) *Gcloud { return NewGcloud(root, cfg, nil) }
	}
	for _, l := range CleanStaleSessions(newG, nil, "") {
		say(l)
	}
	left := 0
	for _, d := range staleSessions("") {
		if !inUse(d) {
			left++
		}
	}
	if left > 0 {
		return 1
	}
	return 0
}
