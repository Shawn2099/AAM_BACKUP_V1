package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Backup key (menu option 3): test a key file, list the keys of the backup service account, make a new key and
// remove the old ones.

// KeyFileInfo is what the tool reads from a key file: never the private key itself.
type KeyFileInfo struct {
	Type, ClientEmail, KeyID, ProjectID string
}

// ReadKeyFile reads the public parts of a key file.
func ReadKeyFile(path string) (KeyFileInfo, []byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return KeyFileInfo{}, nil, err
	}
	var k struct {
		Type        string `json:"type"`
		ClientEmail string `json:"client_email"`
		KeyID       string `json:"private_key_id"`
		ProjectID   string `json:"project_id"`
	}
	if json.Unmarshal(b, &k) != nil || k.Type != "service_account" || k.ClientEmail == "" || k.KeyID == "" {
		return KeyFileInfo{}, nil, errors.New("this is not a Google service account key file (JSON)")
	}
	return KeyFileInfo{k.Type, k.ClientEmail, k.KeyID, k.ProjectID}, b, nil
}

// findKeyFile returns the first *-aam-key.json in the folder, or "".
func findKeyFile(dir string) string {
	m, _ := filepath.Glob(filepath.Join(dir, "*-aam-key.json"))
	if len(m) > 0 {
		return m[0]
	}
	return ""
}

func (a *App) runner() *Runner {
	return &Runner{Cloud: a.C, Store: a.Store, Write: a.Write, Out: a.Out, Sleep: a.Sleep, Retries: a.Retries, Delay: a.Delay, Now: a.Now}
}

// KeysMenu is menu option 3.
func (a *App) KeysMenu(ctx context.Context) {
	a.say("BACKUP KEY")
	t, err := a.FindTarget(ctx)
	if err != nil {
		a.fail("Cannot find the cloud storage", err)
		return
	}
	pol, err := a.C.BucketPolicy(ctx, t.Bucket)
	if err != nil {
		a.fail("Cannot read who has access", err)
		return
	}
	sa := serviceAccountOf(pol, t.Project)
	for {
		fmt.Fprintln(a.Out)
		n, err := a.Pr.Choose("Backup key of "+sa+". What do you want to do?", []string{
			"Test a key file (upload, read and delete a test file with the key itself)",
			"List the keys",
			"Make a new key and remove the old keys",
			"Back to the main menu",
		}, 4)
		if err != nil || n == 3 {
			return
		}
		switch n {
		case 0:
			a.testKey(ctx, t)
		case 1:
			a.listKeys(ctx, sa)
		case 2:
			a.NewKey(ctx, t, sa)
		}
	}
}

func (a *App) testKey(ctx context.Context, t Target) {
	path, err := a.Pr.Ask("Key file", findKeyFile(a.OutDir))
	if err != nil || strings.TrimSpace(path) == "" {
		return
	}
	path = strings.Trim(strings.TrimSpace(path), `"`)
	info, key, err := ReadKeyFile(path)
	if err != nil {
		a.say("  %s: %v", path, err)
		return
	}
	a.say("  The key belongs to %s (key ID %s).", info.ClientEmail, info.KeyID)
	a.say("  Test with this key on the cloud storage %s:", t.Bucket)
	if _, err := a.runner().check(ctx, Plan{Bucket: t.Bucket, KeyPath: path}, key); err != nil {
		a.say("  The key does NOT work: %s", errText(hint(err, Classify(err))))
		a.say("  Make a new key (option 3 of this menu).")
		return
	}
	a.say("  The key works: AAM Backup can write, read and delete in %s.", t.Bucket)
}

func (a *App) listKeys(ctx context.Context, sa string) []KeyInfo {
	ks, err := a.C.ListKeys(ctx, sa)
	if err != nil {
		a.fail("Cannot list the keys", err)
		return nil
	}
	local := ""
	if f := findKeyFile(a.OutDir); f != "" {
		if info, _, err := ReadKeyFile(f); err == nil {
			local = info.KeyID
		}
	}
	if len(ks) == 0 {
		a.say("  The service account has no key. Make a new key (option 3 of this menu).")
		return ks
	}
	a.say("  Keys of %s:", sa)
	for _, k := range ks {
		mark := ""
		if k.ID == local {
			mark = "   <- the key file in this folder"
		}
		a.say("    %s  made %s%s", k.ID, k.Created, mark)
	}
	return ks
}

// NewKey makes a new key, saves it, tests it, and only then removes the old keys.
func (a *App) NewKey(ctx context.Context, t Target, sa string) bool {
	old, err := a.C.ListKeys(ctx, sa)
	if err != nil {
		a.fail("Cannot list the keys", err)
		return false
	}
	path := findKeyFile(a.OutDir)
	if path == "" {
		path = filepath.Join(a.OutDir, Slug(strings.TrimSuffix(t.Project, "-"))+"-aam-key.json")
		if s := strings.Index(t.Bucket, "-aam-backup"); s > 0 {
			path = filepath.Join(a.OutDir, t.Bucket[:s]+"-aam-key.json")
		}
	}
	a.say("This makes a new key for %s and saves it as %s.", sa, path)
	a.say("Then it tests the new key. Only when the test passes it removes the %d old key(s).", len(old))
	a.say("IMPORTANT: AAM Backup stops working with the old key. Give AAM Backup the new key file:")
	a.say("Settings, Cloud, Google Cloud Key, Upload Key (or install AAM Backup again with it).")
	ans, err := a.Pr.Ask("Make a new key and remove the old keys? (yes or no)", "no")
	if err != nil || !strings.HasPrefix(strings.ToLower(ans), "y") {
		a.say("Nothing changed.")
		return false
	}
	if err := ProbeOutputDir(filepath.Dir(path), a.Write); err != nil {
		a.say("%s", OutputFolderError(filepath.Dir(path), err).Error())
		return false
	}
	key, err := a.C.CreateKey(ctx, sa)
	if err != nil {
		a.fail("The new key was not made", err)
		return false
	}
	r := a.runner()
	if err := a.Write(path, key); err != nil {
		a.say("  %s", errText(r.dropUnsavedKey(ctx, sa, key, err)))
		return false
	}
	newID := KeyIDOf(key)
	a.say("  New key saved: %s", path)
	a.say("  Test with the new key:")
	if _, err := r.check(ctx, Plan{Bucket: t.Bucket, KeyPath: path}, key); err != nil {
		a.say("  The test with the new key failed: %s", errText(hint(err, Classify(err))))
		a.say("  The old keys are NOT removed. Wait one minute and test the key file again (option 1).")
		return false
	}
	removed, failed := 0, 0
	for _, k := range old {
		if k.ID == newID {
			continue
		}
		if err := a.C.DeleteKey(ctx, sa, k.ID); err != nil && !isNotFound(err) {
			a.say("  The old key %s could not be removed: %s", k.ID, errText(err))
			failed++
			continue
		}
		removed++
	}
	a.say("  Done: the new key works and %d old key(s) are removed.", removed)
	if failed > 0 {
		a.say("  %d old key(s) are still there. Run this option again later.", failed)
	}
	a.say("  Now give AAM Backup the new key file: Settings, Cloud, Google Cloud Key, Upload Key (or install AAM Backup again).")
	return failed == 0
}
