package web

// P314: a typed or pasted path is cleaned before it is saved: with or without a closing slash, with forward
// slashes, with the quotes of Explorer's "Copy as path", or a NAS path without its two backslashes.

import (
	"net/http"
	"strings"
	"testing"
)

func TestP314_MessySourcePathIsSavedClean(t *testing.T) {
	e := c14Env(t)
	dir := t.TempDir() // C:\...\Temp\...
	messy := `  "` + strings.ReplaceAll(dir, `\`, `/`) + `/"  `

	rec := shSave(t, e, shWith(shForm(e.cur), "source.path", messy))
	shWantCode(t, rec, http.StatusSeeOther)
	if got := shLoad(t, e).Source.Path; got != dir {
		t.Errorf("saved source.path = %q, want %q", got, dir)
	}
}

func TestP314_MessyNASPathAndCloudFolderAreSavedClean(t *testing.T) {
	for _, tc := range []struct{ key, in, want string }{
		{"nas.path", `//nas2/backups/aam/`, `\\nas2\backups\aam`},
		{"nas.path", `"\\nas2\backups\aam\"`, `\\nas2\backups\aam`},
		{"nas.path", `nas2\backups\aam`, `\\nas2\backups\aam`},
		{"cloud.prefix", `/clients/firm1/`, `clients/firm1`},
		{"cloud.prefix", `clients\firm1`, `clients/firm1`},
	} {
		t.Run(tc.key+" "+tc.in, func(t *testing.T) {
			e := c14Env(t)
			rec := shSave(t, e, shWith(shForm(e.cur), tc.key, tc.in))
			shWantCode(t, rec, http.StatusSeeOther)
			saved := shLoad(t, e)
			got := saved.NAS.Path
			if tc.key == "cloud.prefix" {
				got = saved.Cloud.Prefix
			}
			if got != tc.want {
				t.Errorf("saved %s = %q, want %q", tc.key, got, tc.want)
			}
		})
	}
}

// The same folder typed with a closing slash is no change: nothing is saved and no restart is asked.
func TestP314_SamePathWithSlashIsNoChange(t *testing.T) {
	e := c14Env(t)
	form := shWith(shForm(e.cur), "source.path", e.cur.Source.Path+`\`)
	form = shWith(form, "nas.path", e.cur.NAS.Path+`\`)
	rec := shSave(t, e, form)
	shWantCode(t, rec, http.StatusSeeOther)
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "done=nochange") {
		t.Errorf("Location = %q, want done=nochange", loc)
	}
	if e.sets != 0 {
		t.Errorf("SetConfig called %d times for an unchanged path", e.sets)
	}
}
