package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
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

// GcloudFolder is the folder of the kit, next to AAMCloudSetup.exe, that holds the pinned gcloud zip (P310: the zip
// only, unchanged; AAM Cloud Setup unpacks it on this PC, see tools.go).
const GcloudFolder = "gcloud"

// FindGcloud checks a folder given with -gcloud: an unpacked gcloud with bundled Python (tests and the smoke test).
func FindGcloud(dir string) (string, error) {
	if fileExists(filepath.Join(dir, "lib", "gcloud.py")) && fileExists(filepath.Join(dir, "platform", "bundledpython", "python.exe")) {
		return dir, nil
	}
	return "", fmt.Errorf("%s is not a gcloud folder with bundled Python (lib\\gcloud.py and platform\\bundledpython\\python.exe are needed)", dir)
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

// CheckKit is AAMCloudSetup.exe -check: no sign-in, no network, no unpack (so it stays fast). It checks the gcloud zip
// of the kit against the pin built into this program (size and SHA256) and says whether an unpacked copy is on this PC
// and whether it is complete. Only the zip decides the result: a missing or incomplete unpacked copy is simply prepared
// (again) by AAM Cloud Setup. Exit 0 = good, 1 = a problem. With -gcloud <folder>: that unpacked folder must be the
// pinned version and start (gcloud version).
func CheckKit(t *Tools, flagDir string, out io.Writer) int {
	say := func(f string, a ...any) { fmt.Fprintf(out, f+"\n", a...) }
	if testBuild {
		say("NOTE: this is a TEST build of AAMCloudSetup.exe (test kit).")
	}
	if flagDir != "" {
		return checkFolder(flagDir, t.Pin, say)
	}
	if err := CheckZip(t.Zip, t.Pin); err != nil {
		say("gcloud zip: FAILED. %s", errText(err))
		say("Cloud Setup check: FAILED")
		return 1
	}
	say("gcloud zip: OK (%s is the pinned gcloud %s, SHA256 checked)", t.Zip, t.Pin.Version)
	say("%s", t.Status())
	say("Cloud Setup check: OK")
	return 0
}

// checkFolder checks an unpacked gcloud folder: the pinned version, and gcloud starts.
func checkFolder(dir string, pin Pin, say func(string, ...any)) int {
	root, err := FindGcloud(dir)
	if err != nil {
		say("gcloud: NOT FOUND. %s", err.Error())
		say("Cloud Setup check: FAILED")
		return 1
	}
	bad := 0
	if v := GcloudVersionFile(root); v != pin.Version {
		say("gcloud version: %s, but the pinned version is %s.", nz(v, "unknown"), pin.Version)
		bad++
	}
	got, err := RunGcloudVersion(root)
	if err != nil {
		say("gcloud start: FAILED (%s)", errText(err))
		bad++
	} else {
		say("gcloud start: OK (gcloud version says %s in %s)", got, root)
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
	defer markOwner(dir).Unlock() // let go of the owner lock before the delete above (defers run last first)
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
