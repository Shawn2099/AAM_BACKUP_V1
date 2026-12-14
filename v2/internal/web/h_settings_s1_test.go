package web

// 2.1.1 S1: advanced fields sit in fold-outs, closed unless one of their fields has a problem or a warning. A
// field in a fold-out is on the page like any other.

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestS1_AdvancedFoldOuts(t *testing.T) {
	e := c14Env(t)
	body := u1Page(t, e)
	if strings.Contains(body, "<details open") || !strings.Contains(body, "<summary>Advanced Settings</summary>") {
		t.Errorf("want closed fold-outs on a page without problems")
	}
	for key := range settingsAdvancedKeys {
		if !settingFieldKeys[key] {
			t.Errorf("advanced key %q is not a settings field", key)
		}
		if !strings.Contains(body, `id="f-`+key) {
			t.Errorf("field %q is not on the page", key)
		}
	}
	for _, w := range []string{"Backup Mode", "To change this, run the AAM Backup installer again.", "Weekly Check Nights", "Cloud: Sunday night", "NAS: Saturday night"} {
		if !strings.Contains(body, w) {
			t.Errorf("the page lacks %q", w)
		}
	}

	rec := shSave(t, e, shWith(shForm(e.cur), "cloud.max_hours", "99"))
	shWantCode(t, rec, http.StatusUnprocessableEntity)
	body = rec.Body.String()
	if n := strings.Count(body, "<details open>"); n != 1 {
		t.Errorf("%d open fold-outs, want 1", n)
	}
	if !regexp.MustCompile(`(?s)id="g-cloud".*?<details open>.*?name="cloud.max_hours".*?<p class="error" role="alert">.*?</details>`).MatchString(body) {
		t.Errorf("the fold-out with the error is not open")
	}
}
