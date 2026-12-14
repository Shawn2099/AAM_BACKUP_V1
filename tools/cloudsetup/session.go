package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
}

// NewSession makes the private configuration folder.
func NewSession(root string, log *Log) (*Session, error) {
	dir, err := os.MkdirTemp("", SessionPrefix+"*")
	if err != nil {
		return nil, fmt.Errorf("cannot make the gcloud settings folder in the temp folder: %w", err)
	}
	markOwner(dir)
	return &Session{G: NewGcloud(root, dir, log), Dir: dir}, nil
}

// ownerFile holds the process id of the run that uses a gcloud settings folder, so that a second Cloud Setup window
// (or a running CHECK THIS KIT) never cleans up a folder that is still in use.
const ownerFile = "aam-owner-pid.txt"

func markOwner(dir string) {
	_ = os.WriteFile(filepath.Join(dir, ownerFile), []byte(strconv.Itoa(os.Getpid())), 0o600)
}

// inUse says whether the run that made the folder still runs. A folder without the file is from a killed run.
func inUse(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, ownerFile))
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	return err == nil && pid != os.Getpid() && processAlive(pid)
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
		s.closed = closeConfig(s.G, s.Dir)
	})
	return s.closed
}

// closeConfig revokes every sign-in of the configuration folder dir and deletes the folder.
func closeConfig(g *Gcloud, dir string) []string {
	var lines []string
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if hasCredentials(dir) {
		if _, err := g.Run(ctx, []string{"auth", "revoke", "--all"}, RunOpt{}); err != nil {
			lines = append(lines, "The sign-in could not be cancelled at Google ("+errText(err)+"). It is deleted from this PC anyway. To be sure, the client can remove \"Google Cloud SDK\" at https://myaccount.google.com/permissions.")
		} else {
			lines = append(lines, "Signed out: the sign-in is cancelled at Google.")
		}
	}
	if err := removeAllRetry(dir); err != nil {
		lines = append(lines, "The gcloud settings folder could not be deleted: "+dir+" ("+err.Error()+"). Delete it by hand.")
	} else {
		lines = append(lines, "The gcloud settings folder is deleted. Nothing of the sign-in stays on this PC.")
	}
	g.Log.Printf("Clean up of %s: %s", dir, strings.Join(lines, " "))
	return lines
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
	for i := 0; i < 10; i++ {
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
	matches, _ := filepath.Glob(filepath.Join(os.TempDir(), SessionPrefix+"*"))
	var lines []string
	for _, d := range matches {
		if SameFolder(d, keep) {
			continue
		}
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			continue
		}
		if inUse(d) {
			continue // another Cloud Setup window or a CHECK THIS KIT that still runs
		}
		lines = append(lines, "An earlier run left a gcloud settings folder: "+d+". It is cleaned up now.")
		lines = append(lines, closeConfig(newG(d), d)...)
	}
	return lines
}
