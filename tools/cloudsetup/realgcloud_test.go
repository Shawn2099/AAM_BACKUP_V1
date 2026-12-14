package main

// The REAL smoke test of the pinned gcloud, with no sign-in and no change at Google. It runs only when
// AAM_TEST_GCLOUD names an unpacked gcloud folder (for example the gcloud folder of a built kit):
//   $env:AAM_TEST_GCLOUD = "<kit>\gcloud"; go test -run TestRealGcloud -v .
// It proves: the version is the pinned one; "gcloud version" and "gcloud config list" run with the private configuration
// folder of a session; gcloud reads prompts, usage reporting, the survey and the update check as off (config get); and
// nothing is written outside that folder: not in the gcloud folder itself, not in %APPDATA%\gcloud, not at the top of
// %APPDATA%, %LOCALAPPDATA%, the user profile or TEMP (apart from the session folder, which Close deletes).

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// snapTree lists every file of root with its size and time (a change of any file shows).
func snapTree(t *testing.T, root string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		m[rel] = fi.ModTime().UTC().Format(time.RFC3339Nano) + " " + itoa(int(fi.Size()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// snapTop lists the names at the top of a folder.
func snapTop(t *testing.T, dir string) map[string]bool {
	t.Helper()
	m := map[string]bool{}
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		m[e.Name()] = true
	}
	return m
}

func diffKeys[V comparable](a, b map[string]V) []string {
	var d []string
	for k, v := range b {
		if av, ok := a[k]; !ok || av != v {
			d = append(d, k)
		}
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			d = append(d, "deleted: "+k)
		}
	}
	sort.Strings(d)
	return d
}

func TestRealGcloudRunsIsolated(t *testing.T) {
	root := os.Getenv("AAM_TEST_GCLOUD")
	zipPath := os.Getenv("AAM_TEST_GCLOUD_ZIP")
	if root == "" && zipPath == "" {
		t.Skip("AAM_TEST_GCLOUD (a real unpacked gcloud folder) or AAM_TEST_GCLOUD_ZIP (the real pinned zip) is not set")
	}
	appdataG := filepath.Join(os.Getenv("APPDATA"), "gcloud")
	_, appErr := os.Stat(appdataG)
	profileG := filepath.Join(os.Getenv("USERPROFILE"), ".config", "gcloud")
	_, profErr := os.Stat(profileG)
	beforeProfile := snapTop(t, os.Getenv("USERPROFILE"))
	beforeAppData := snapTop(t, os.Getenv("APPDATA"))
	beforeLocal := snapTop(t, os.Getenv("LOCALAPPDATA"))
	beforeTemp := snapTop(t, os.TempDir())
	if zipPath != "" {
		// The real preparation, as AAM Cloud Setup does it on a client's PC (P310): the pin check of the zip, the
		// unpack, the marker, gcloud version. Into a short temp folder of the test, timed.
		short, err := os.MkdirTemp("", "aamt-") // short: the deepest gcloud file must stay under the path limit
		if err != nil {
			t.Fatal(err)
		}
		defer removeTreeRetry(short, time.Minute)
		base := filepath.Join(short, "AAMCloudSetup")
		var out bytes.Buffer
		tl := &Tools{Zip: zipPath, Pin: GcloudPin(), Bases: []string{base}, Out: &out}
		start := time.Now()
		r, release, err := tl.Prepare(context.Background())
		if err != nil {
			t.Fatalf("Prepare: %v\n%s", err, out.String())
		}
		t.Logf("first preparation (pin check, unpack, marker, gcloud version): %.1f s", time.Since(start).Seconds())
		release()
		start = time.Now()
		r2, release, err := tl.Prepare(context.Background())
		if err != nil || r2 != r {
			t.Fatalf("second Prepare: %v %s", err, r2)
		}
		release()
		t.Logf("second run (pin check, quick check, gcloud version, no unpack): %.1f s", time.Since(start).Seconds())
		if strings.Count(out.String(), "Google tools ready") != 1 || !strings.Contains(out.String(), "Google tools: ready in") {
			t.Errorf("output:\n%s", out.String())
		}
		root = r
	}
	if _, err := FindGcloud(root); err != nil {
		t.Fatal(err)
	}
	beforeTree := snapTree(t, root)

	var logBuf bytes.Buffer
	log := NewLog(&logBuf)
	s, err := NewSession(root, log)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	out, err := s.G.Run(ctx, []string{"version", "--format=json"}, RunOpt{})
	if err != nil {
		t.Fatalf("gcloud version: %v", err)
	}
	if !strings.Contains(string(out), `"Google Cloud SDK": "`+GcloudPin().Version+`"`) {
		t.Errorf("gcloud version is not the pinned %s: %s", GcloudPin().Version, out)
	}
	if _, err := s.G.Run(ctx, []string{"config", "list", "--format=json"}, RunOpt{}); err != nil {
		t.Fatalf("gcloud config list: %v", err)
	}
	// gcloud itself must see prompts, usage reporting and the survey as off (from the environment of the session).
	for _, prop := range []string{"core/disable_prompts", "core/disable_usage_reporting", "survey/disable_prompts", "component_manager/disable_update_check"} {
		v, err := s.G.Run(ctx, []string{"config", "get", prop}, RunOpt{})
		got := strings.ToLower(strings.TrimSpace(string(v)))
		if err != nil || (got != "true" && got != "1") {
			t.Errorf("gcloud config get %s = %q (%v), want true", prop, got, err)
		}
	}
	acct, _ := s.G.Run(ctx, []string{"config", "get", "account"}, RunOpt{})
	if strings.TrimSpace(string(acct)) != "" {
		t.Errorf("an account is set in a new session: %q", acct)
	}
	// Everything gcloud wrote is in the session folder.
	if _, err := os.Stat(s.Dir); err != nil {
		t.Fatalf("session folder: %v", err)
	}
	lines := s.Close()
	if _, err := os.Stat(s.Dir); !os.IsNotExist(err) {
		t.Errorf("the session folder %s is still there after Close: %v", s.Dir, lines)
	}

	if d := diffKeys(beforeTree, snapTree(t, root)); len(d) > 0 {
		t.Errorf("gcloud wrote into its own folder (%d changes), for example %v", len(d), d[:min(5, len(d))])
	}
	if _, err := os.Stat(appdataG); appErr != nil && err == nil {
		t.Errorf("%s was made", appdataG)
	}
	if _, err := os.Stat(profileG); profErr != nil && err == nil {
		t.Errorf("%s was made", profileG)
	}
	if d := diffKeys(beforeProfile, snapTop(t, os.Getenv("USERPROFILE"))); len(d) > 0 {
		t.Errorf("new names at the top of the user profile: %v", d)
	}
	if d := diffKeys(beforeAppData, snapTop(t, os.Getenv("APPDATA"))); len(d) > 0 {
		t.Errorf("new names at the top of %%APPDATA%%: %v", d)
	}
	if d := diffKeys(beforeLocal, snapTop(t, os.Getenv("LOCALAPPDATA"))); len(d) > 0 {
		t.Errorf("new names at the top of %%LOCALAPPDATA%%: %v", d)
	}
	var newTemp []string
	for k := range snapTop(t, os.TempDir()) {
		if !beforeTemp[k] && strings.HasPrefix(k, "aam-gcloud-") {
			newTemp = append(newTemp, k)
		}
	}
	if len(newTemp) > 0 {
		t.Errorf("session folders left in TEMP: %v", newTemp)
	}
	t.Logf("log of the run:\n%s", logBuf.String())
	t.Logf("cleanup lines: %v", lines)
}
