package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed gcloud.pin
var pinText string

// Pin is the gcloud version that the kit carries (gcloud.pin, shared with build_kit.ps1).
type Pin struct {
	Version, URL, SHA256 string
	Bytes                int64
}

// GcloudPin reads gcloud.pin.
func GcloudPin() Pin {
	var p Pin
	for _, l := range strings.Split(pinText, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		switch k {
		case "version":
			p.Version = v
		case "url":
			p.URL = v
		case "sha256":
			p.SHA256 = v
		case "bytes":
			p.Bytes, _ = strconv.ParseInt(v, 10, 64)
		}
	}
	return p
}

// GcloudFolder is the folder of gcloud in the kit, next to AAMCloudSetup.exe.
const GcloudFolder = "gcloud"

// ManifestFile lists every file of the gcloud folder with its SHA256 (made by build_kit.ps1). SHA256SUMS has the hash
// of this list, so the 34,000 gcloud files are checked without 34,000 lines in SHA256SUMS.
const ManifestFile = "GCLOUD_FILES.txt"

// ErrNoGcloud is said when the gcloud folder is missing.
var ErrNoGcloud = errors.New("The folder \"gcloud\" is not next to AAMCloudSetup.exe. AAM Cloud Setup needs it (Google's own command line tool). Copy the WHOLE support kit folder again, then run CHECK THIS KIT.cmd.")

// FindGcloud returns the gcloud root: the folder given with -gcloud, or "gcloud" next to the program.
func FindGcloud(flagDir, exeDir string) (string, error) {
	dirs := []string{flagDir}
	if flagDir == "" {
		dirs = []string{filepath.Join(exeDir, GcloudFolder)}
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if fileExists(filepath.Join(d, "lib", "gcloud.py")) && fileExists(filepath.Join(d, "platform", "bundledpython", "python.exe")) {
			return d, nil
		}
		if flagDir != "" {
			return "", fmt.Errorf("%s is not a gcloud folder with bundled Python (lib\\gcloud.py and platform\\bundledpython\\python.exe are needed)", d)
		}
	}
	return "", ErrNoGcloud
}

func fileExists(p string) bool { fi, err := os.Stat(p); return err == nil && !fi.IsDir() }

// GcloudVersionFile reads the VERSION file of the gcloud folder.
func GcloudVersionFile(root string) string {
	b, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Manifest is GCLOUD_FILES.txt.
type Manifest struct {
	Version string
	Files   int
	Bytes   int64
	Hash    map[string]string // relative path (backslashes, lower case) -> sha256
}

// ReadManifest reads GCLOUD_FILES.txt.
func ReadManifest(path string) (Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return Manifest{}, err
	}
	defer f.Close()
	m := Manifest{Hash: map[string]string{}}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		l := strings.TrimRight(sc.Text(), "\r")
		switch {
		case l == "" || strings.HasPrefix(l, "#"):
		case strings.HasPrefix(l, "version "):
			m.Version = strings.TrimPrefix(l, "version ")
		case strings.HasPrefix(l, "files "):
			m.Files, _ = strconv.Atoi(strings.TrimPrefix(l, "files "))
		case strings.HasPrefix(l, "bytes "):
			m.Bytes, _ = strconv.ParseInt(strings.TrimPrefix(l, "bytes "), 10, 64)
		default:
			h, p, ok := strings.Cut(l, "  ")
			if !ok || len(h) != 64 {
				return m, fmt.Errorf("%s: a line cannot be read: %q", filepath.Base(path), l)
			}
			m.Hash[strings.ToLower(p)] = strings.ToLower(h)
		}
	}
	if err := sc.Err(); err != nil {
		return m, err
	}
	if m.Files != len(m.Hash) {
		return m, fmt.Errorf("%s says %d files but lists %d", filepath.Base(path), m.Files, len(m.Hash))
	}
	return m, nil
}

// VerifyGcloud compares the gcloud folder with the manifest. It returns plain problem lines (none = all good) and the
// number of files that match.
func VerifyGcloud(root string, m Manifest) (problems []string, matched int) {
	seen := map[string]bool{}
	var extra []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			problems = append(problems, "cannot read "+p+": "+err.Error())
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		key := strings.ToLower(rel)
		want, ok := m.Hash[key]
		if !ok {
			extra = append(extra, rel)
			return nil
		}
		seen[key] = true
		got, herr := sha256File(p)
		if herr != nil || got != want {
			problems = append(problems, "changed or unreadable: gcloud\\"+rel)
			return nil
		}
		matched++
		return nil
	})
	var missing []string
	for k := range m.Hash {
		if !seen[k] {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		problems = append(problems, fmt.Sprintf("%d gcloud file(s) missing, for example gcloud\\%s", len(missing), missing[0]))
	}
	if len(extra) > 0 {
		problems = append(problems, fmt.Sprintf("%d file(s) in the gcloud folder that do not belong there, for example gcloud\\%s", len(extra), extra[0]))
	}
	return problems, matched
}

func sha256File(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// CheckKit is AAMCloudSetup.exe -check: no sign-in, no network. It says whether gcloud is there, which version it is
// against the pinned one, whether every gcloud file matches GCLOUD_FILES.txt, and whether gcloud starts (gcloud
// version, with a private configuration folder that is deleted again). Exit 0 = all good, 1 = a problem.
func CheckKit(flagDir, exeDir string, out io.Writer) int {
	pin := GcloudPin()
	bad := 0
	say := func(f string, a ...any) { fmt.Fprintf(out, f+"\n", a...) }
	root, err := FindGcloud(flagDir, exeDir)
	if err != nil {
		say("gcloud: NOT FOUND. %s", err.Error())
		say("Cloud Setup check: FAILED")
		return 1
	}
	say("gcloud: found (%s)", root)
	v := GcloudVersionFile(root)
	if v == pin.Version {
		say("gcloud version: %s (pinned: %s)", v, pin.Version)
	} else {
		say("gcloud version: %s, but the pinned version is %s. Build the kit again.", nz(v, "unknown"), pin.Version)
		bad++
	}
	mpath := filepath.Join(exeDir, ManifestFile)
	if flagDir != "" {
		mpath = filepath.Join(filepath.Dir(root), ManifestFile)
	}
	if m, err := ReadManifest(mpath); err != nil {
		say("gcloud files: the list %s cannot be read (%v).", ManifestFile, err)
		bad++
	} else {
		probs, n := VerifyGcloud(root, m)
		if len(probs) == 0 {
			say("gcloud files: all %d match %s", n, ManifestFile)
		} else {
			say("gcloud files: %d of %d match. %s", n, m.Files, strings.Join(probs, "; "))
			bad++
		}
		if m.Version != pin.Version {
			say("gcloud files: the list is for version %s, the pinned version is %s.", m.Version, pin.Version)
			bad++
		}
	}
	got, err := RunGcloudVersion(root)
	if err != nil {
		say("gcloud start: FAILED (%s)", errText(err))
		bad++
	} else {
		say("gcloud start: OK (gcloud version says %s)", got)
		if got != pin.Version {
			bad++
		}
	}
	if bad > 0 {
		say("Cloud Setup check: FAILED")
		return 1
	}
	say("Cloud Setup check: OK")
	return 0
}

// RunGcloudVersion runs "gcloud version" with a new private configuration folder and deletes it again.
func RunGcloudVersion(root string) (string, error) {
	dir, err := os.MkdirTemp("", SessionPrefix+"check-*")
	if err != nil {
		return "", err
	}
	defer removeAllRetry(dir)
	markOwner(dir)
	g := NewGcloud(root, dir, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := g.Run(ctx, []string{"version", "--format=json"}, RunOpt{})
	if err != nil {
		return "", err
	}
	var v map[string]any
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("gcloud version gave an answer that cannot be read")
	}
	s, _ := v["Google Cloud SDK"].(string)
	if s == "" {
		return "", fmt.Errorf("gcloud version did not say its version")
	}
	return s, nil
}
