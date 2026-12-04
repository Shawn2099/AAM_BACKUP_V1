//go:build sim

package actors

import "testing"

// page is shaped like web/templates/settings.html renders it.
const page = `<h1>Settings</h1><div class="settings-page">
<form method="post" action="/settings">
<section id="g-nas"><h2>Office NAS backup</h2>
<div class="field">
<label for="f-nas.schedule">Schedule</label>
<input id="f-nas.schedule" type="text" name="nas.schedule" value="daily 23:00">
</div>
<div class="field">
<label class="check" for="f-nas.wol.enabled"><input id="f-nas.wol.enabled" type="checkbox" name="nas.wol.enabled" value="on"> Wake</label>
</div>
<div class="field">
<label class="check" for="f-jobs.weekly_report"><input id="f-jobs.weekly_report" type="checkbox" name="jobs.weekly_report" value="on" checked> Weekly</label>
</div>
<div class="field"><label for="f-notifications.to">To</label>
<textarea id="f-notifications.to" name="notifications.to" rows="3">a@lab.local
b&amp;c@lab.local</textarea></div>
<div class="field"><input id="f-firm_name" type="text" name="firm_name" value="AAM Lab &quot;L20&quot;"></div>
</section><button type="submit">Save settings</button>
</form>
<section id="mail"><form method="post" action="/settings/secret">
<input type="hidden" name="name" value="smtp_password"><input id="smtp-value" type="password" name="value"></form></section>`

func TestSettingsFormKeepsEveryField(t *testing.T) {
	f, err := SettingsForm(page)
	if err != nil {
		t.Fatal(err)
	}
	if f.Get("nas.schedule") != "daily 23:00" || f.Get("jobs.weekly_report") != "on" || f.Has("nas.wol.enabled") {
		t.Fatalf("form %v", f)
	}
	if f.Get("notifications.to") != "a@lab.local\nb&c@lab.local" || f.Get("firm_name") != `AAM Lab "L20"` {
		t.Fatalf("form %v", f)
	}
	if f.Has("name") || f.Has("value") {
		t.Fatalf("the secret form must not be posted: %v", f)
	}
	if err := SetField(f, page, "nas.schedule", "manual"); err != nil || f.Get("nas.schedule") != "manual" {
		t.Fatalf("set: %v %v", err, f)
	}
	if err := SetField(f, page, "jobs.weekly_report", "off"); err != nil || f.Has("jobs.weekly_report") {
		t.Fatalf("box off: %v %v", err, f)
	}
	if err := SetField(f, page, "nas.wol.enabled", "on"); err != nil || f.Get("nas.wol.enabled") != "on" {
		t.Fatalf("box on: %v %v", err, f)
	}
	if err := SetField(f, page, "no.such", "1"); err == nil {
		t.Fatal("unknown key accepted")
	}
}
