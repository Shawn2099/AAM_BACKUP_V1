package web

// UI-H1 (UI flow findings 2026-12-04): a source.path that is an existing FILE was saved and went live, because the
// P251 save check only asked whether the path exists. The save must refuse a file with 422 and save nothing.

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUIH1_SourcePathThatIsAFileIsRefused(t *testing.T) {
	e := c14Env(t)
	old := e.cur.Source.Path
	before := shFile(t, e)
	file := filepath.Join(t.TempDir(), "notepad.exe")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	rec := shSave(t, e, shWith(shForm(e.cur), "source.path", file))
	shWantCode(t, rec, http.StatusUnprocessableEntity)
	if !strings.Contains(rec.Body.String(), "Source folder: this is a file, not a folder.") {
		t.Errorf("422 page lacks the file-not-folder message; body starts %.300q", rec.Body.String())
	}
	if !bytes.Equal(before, shFile(t, e)) {
		t.Errorf("config file changed by a refused save")
	}
	if e.sets != 0 || e.cur.Source.Path != old {
		t.Errorf("live config changed by a refused save: sets %d, source.path %q", e.sets, e.cur.Source.Path)
	}
}
