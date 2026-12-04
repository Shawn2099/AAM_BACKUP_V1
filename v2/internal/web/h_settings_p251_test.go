package web

// ---------------------------------------------------------------------------
// P251: the client changes the source folder later in the dashboard (Settings > Source folder).
//   - a save of an existing folder is stored, goes live through SetConfig and needs no restart (the runner and
//     every other reader take the config from the live pointer; see core/runner TestP251_...);
//   - a folder that does not exist is refused with a message on the field; nothing is saved;
//   - while a backup runs the change is refused (WEB-705 / WEB-708 cover the 409; checked here for source.path
//     with the page text the client sees).
// The rig is the C14 rig (fy mode, NAS and cloud).
// ---------------------------------------------------------------------------

import (
	"bytes"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func TestP251_SourcePathSaveGoesLiveWithoutRestart(t *testing.T) {
	e := c14Env(t)
	newSrc := t.TempDir()

	rec := shSave(t, e, shWith(shForm(e.cur), "source.path", newSrc))
	shWantCode(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "done=saved") {
		t.Errorf("Location = %q, want done=saved (no restart notice for the source folder)", loc)
	}
	if e.sets != 1 || e.cur.Source.Path != newSrc {
		t.Errorf("live config: SetConfig calls %d, source.path %q, want 1 and %q", e.sets, e.cur.Source.Path, newSrc)
	}
	if got := shLoad(t, e).Source.Path; got != newSrc {
		t.Errorf("saved file source.path = %q, want %q", got, newSrc)
	}
	if e.restartN != 0 {
		t.Errorf("restart requested %d times, want 0", e.restartN)
	}
}

func TestP251_SourcePathMissingFolderIsRefused(t *testing.T) {
	e := c14Env(t)
	old := e.cur.Source.Path
	before := shFile(t, e)
	missing := filepath.Join(t.TempDir(), "no-such-folder")

	rec := shSave(t, e, shWith(shForm(e.cur), "source.path", missing))
	shWantCode(t, rec, http.StatusUnprocessableEntity)
	if !strings.Contains(rec.Body.String(), "does not exist") {
		t.Errorf("422 page lacks the message that the folder does not exist; body starts %.300q", rec.Body.String())
	}
	if !bytes.Equal(before, shFile(t, e)) {
		t.Errorf("config file changed by a refused save")
	}
	if e.sets != 0 || e.cur.Source.Path != old {
		t.Errorf("live config changed by a refused save: sets %d, source.path %q", e.sets, e.cur.Source.Path)
	}
}

func TestP251_SourcePathChangeWhileBackupRunsIsRefused(t *testing.T) {
	e := c14Env(t)
	old := e.cur.Source.Path
	c14Running(t, e, "backup", "cloud")

	rec := shSave(t, e, shWith(shForm(e.cur), "source.path", t.TempDir()))
	shWantCode(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "source.path") {
		t.Errorf("409 page does not name source.path")
	}
	if e.sets != 0 || e.cur.Source.Path != old {
		t.Errorf("live config changed by a refused save")
	}
}
