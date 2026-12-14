//go:build sim

// Package office is the office actor of the harness (HARNESS.md section 3): a seeded, repeatable model of
// staff working on the source folder with ordinary Windows file calls, real handles and real ACLs.
// Every change goes into the journal before it is made.
package office

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MarkerName is the file the harness puts in every root it creates. The actor refuses a root without it,
// so a wrong path can never be churned or deleted. The judge ignores it.
const MarkerName = "_aamsim_root.json"

type marker struct {
	AAMSim  string    `json:"aamsim"`
	Token   string    `json:"token"`
	Created time.Time `json:"created"`
	Note    string    `json:"note"`
}

// Root is a source root the harness created and may act in.
type Root struct {
	dir   string
	token string
}

// Dir returns the absolute root folder.
func (r *Root) Dir() string { return r.dir }

// CreateRoot makes dir a harness root: dir must not exist or be an empty folder, and must not be a
// drive root. It writes the marker.
func CreateRoot(dir string, now time.Time) (*Root, error) {
	abs, err := cleanAbs(dir)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(abs); err == nil {
		if !fi.IsDir() || isLink(fi) {
			return nil, fmt.Errorf("root %s exists and is not a plain folder", abs)
		}
		ents, err := os.ReadDir(abs)
		if err != nil {
			return nil, err
		}
		if len(ents) > 0 {
			return nil, fmt.Errorf("root %s is not empty; the harness only creates roots in new or empty folders", abs)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	m := marker{AAMSim: "root", Token: hex.EncodeToString(tok), Created: now, Note: "Created by aamsim. The office actor acts only in folders holding this file."}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(abs, MarkerName), b, 0o644); err != nil {
		return nil, err
	}
	return &Root{dir: abs, token: m.Token}, nil
}

// OpenRoot opens an existing harness root. It fails unless the marker is present and valid and the root
// is a plain folder (not a link or junction).
func OpenRoot(dir string) (*Root, error) {
	abs, err := cleanAbs(dir)
	if err != nil {
		return nil, err
	}
	fi, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() || isLink(fi) {
		return nil, fmt.Errorf("root %s is not a plain folder", abs)
	}
	mp := filepath.Join(abs, MarkerName)
	mfi, err := os.Lstat(mp)
	if err != nil {
		return nil, fmt.Errorf("refusing %s: no harness marker %s (the harness acts only in roots it created): %w", abs, MarkerName, err)
	}
	if !mfi.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing %s: marker is not a regular file", abs)
	}
	b, err := os.ReadFile(mp)
	if err != nil {
		return nil, err
	}
	var m marker
	if err := json.Unmarshal(b, &m); err != nil || m.AAMSim != "root" || len(m.Token) != 32 {
		return nil, fmt.Errorf("refusing %s: marker %s is not a harness marker", abs, MarkerName)
	}
	return &Root{dir: abs, token: m.Token}, nil
}

func cleanAbs(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("root path is empty")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	vol := filepath.VolumeName(abs)
	if abs == vol || abs == vol+`\` || abs == `\` {
		return "", fmt.Errorf("refusing a drive root %q as a harness root", abs)
	}
	return abs, nil
}

func isLink(fi fs.FileInfo) bool {
	return fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0
}

// Abs turns a journal path (relative, "/" separated) into an absolute path inside the root. It refuses
// anything that could leave the root: absolute paths, drive letters, "..", empty or "." parts, the
// marker itself, and any existing part of the path that is a link or junction.
func (r *Root) Abs(rel string) (string, error) {
	if rel == "" {
		return "", errors.New("empty path")
	}
	if strings.ContainsAny(rel, `\:`) || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("refusing path %q: not a relative journal path", rel)
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", fmt.Errorf("refusing path %q: bad part %q", rel, p)
		}
		if strings.TrimRight(p, " .") != p {
			return "", fmt.Errorf("refusing path %q: part %q ends with a space or dot", rel, p)
		}
	}
	if strings.EqualFold(rel, MarkerName) {
		return "", fmt.Errorf("refusing to touch the harness marker")
	}
	full := filepath.Join(append([]string{r.dir}, parts...)...)
	cur := r.dir
	for _, p := range parts {
		cur = filepath.Join(cur, p)
		fi, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			// Unreadable parts (a denied folder) are not links; the action itself will fail if it must.
			continue
		}
		if isLink(fi) {
			return "", fmt.Errorf("refusing path %q: %s is a link or junction", rel, cur)
		}
	}
	if !strings.HasPrefix(full, r.dir+`\`) {
		return "", fmt.Errorf("refusing path %q: outside the root", rel)
	}
	return full, nil
}

// Rel turns an absolute path inside the root into a journal path.
func (r *Root) Rel(abs string) (string, error) {
	rel, err := filepath.Rel(r.dir, abs)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("%s is not inside %s", abs, r.dir)
	}
	return filepath.ToSlash(rel), nil
}
