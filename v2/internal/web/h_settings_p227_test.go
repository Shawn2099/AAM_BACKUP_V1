package web

import (
	"net/http"
	"strings"
	"testing"
)

// P227: a key the service reads only at start answers restart_settings (bucket), a live key answers
// plain saved (bandwidth limit), listen keeps its own message, and both together say both. The notice
// text points at the Restart section of the same page.
func TestP227_SettingsSaveRestartNotice(t *testing.T) {
	cases := []struct {
		name string
		kv   []string
		loc  string
	}{
		{"restart key", []string{"cloud.bucket", "other-bucket"}, "/settings?done=restart_settings"},
		{"live key", []string{"cloud.bwlimit", "5M"}, "/settings?done=saved"},
		{"listen", []string{"dashboard.listen", "0.0.0.0:9443"}, "/settings?done=restart_needed"},
		{"both", []string{"cloud.prefix", "pfx", "dashboard.listen", "0.0.0.0:9443"}, "/settings?done=restart_both"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, _ := hstConfig(t, "fy", false)
			e := shEnv(t, cfg, srvNow, nil)
			rec := shSave(t, e, shWith(shForm(e.cur), c.kv...))
			shWantLoc(t, rec, c.loc)
		})
	}
	for done, want := range map[string]string{
		"restart_settings": "AAM Backup saved the settings. The change starts to work after a restart. Use the Restart section below.",
		"saved":            "AAM Backup saved the settings.",
		"restart_needed":   "AAM Backup saved the settings. The new dashboard address works after you restart AAM Backup.",
	} {
		cfg, _ := hstConfig(t, "fy", false)
		e := shEnv(t, cfg, srvNow, nil)
		rec := hdDo(t, e.hdE, hdAdmin, http.MethodGet, "/settings?done="+done, nil, "")
		body := rec.Body.String()
		if !strings.Contains(body, want) {
			t.Errorf("done=%s: page lacks %q", done, want)
		}
		if hasLink := strings.Contains(body, `href="#restart"`); hasLink != (done == "restart_settings") {
			t.Errorf("done=%s: restart link present = %v", done, hasLink)
		}
		if !strings.Contains(body, `id="restart"`) {
			t.Errorf("done=%s: no restart section", done)
		}
	}
}
