package web

// W5 fixes of the Settings page: one list "Look At These Settings" for errors and warnings, a target for every
// link, Firm Name in Files To Back Up, one Advanced fold-out, headings that are not doubled.

import (
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

var w5LookHref = regexp.MustCompile(`<a href="#(field-[^"]+)">`)

func w5Section(t *testing.T, body, id string) string {
	t.Helper()
	i := strings.Index(body, `<div class="set-section" id="`+id+`">`)
	if i < 0 {
		t.Fatalf("no section %s", id)
	}
	rest := body[i+10:]
	if j := strings.Index(rest, `<div class="set-section"`); j >= 0 {
		return body[i : i+10+j]
	}
	return body[i:]
}

func TestW5_LookListHasEveryProblemAndEveryLinkHasATarget(t *testing.T) {
	e := c14Env(t) // warnings: the schedules start outside the night window, and the two windows overlap
	rec := shSave(t, e, shWith(shForm(e.cur), "cloud.max_hours", "99", "nas.schedule.kind", "weekly", "nas.schedule.weekday", "", "network.proxy", "ftp://x"))
	shWantCode(t, rec, http.StatusUnprocessableEntity)
	for name, body := range map[string]string{"refused": rec.Body.String(), "plain": u1Page(t, e)} {
		if n := strings.Count(body, "<h2>Look At These Settings</h2>"); n != 1 {
			t.Errorf("%s: %d lists, want 1", name, n)
		}
		list := regexp.MustCompile(`(?s)<div class="note look-list">.*?</div>`).FindString(body)
		if list == "" {
			t.Fatalf("%s: no list", name)
		}
		items := regexp.MustCompile(`(?s)<li>.*?</li>`).FindAllString(list, -1)
		for _, it := range items {
			txt := html.UnescapeString(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(it, ""))
			if !strings.HasSuffix(txt, ".") {
				t.Errorf("%s: item without a full stop: %q", name, txt)
			}
			if !strings.Contains(txt, " > ") {
				t.Errorf("%s: item does not name its section: %q", name, txt)
			}
		}
		if strings.Contains(body, `<p class="note">`) {
			t.Errorf("%s: a separate warning banner is left", name)
		}
		for _, m := range w5LookHref.FindAllStringSubmatch(list, -1) {
			if !strings.Contains(body, `id="`+m[1]+`"`) {
				t.Errorf("%s: the link #%s has no target", name, m[1])
			}
		}
		if len(w5LookHref.FindAllString(list, -1)) < 2 {
			t.Errorf("%s: want several links in %q", name, list)
		}
	}
	body := rec.Body.String()
	// A schedule error and a schedule warning both link to a target.
	for _, id := range []string{"field-nas.schedule", "field-cloud.schedule", "field-cloud.max_hours", "field-network.proxy"} {
		if !strings.Contains(body, `<a href="#`+id+`">`) || !strings.Contains(body, `id="`+id+`"`) {
			t.Errorf("no link or no target for %s", id)
		}
	}
	// The sentence of a warning is not repeated at the field.
	if n := strings.Count(body, "starts outside the night window"); n != 1 {
		t.Errorf("the outside-window sentence shows %d times, want 1 (the cloud schedule, in the list only; the NAS schedule has an error)", n)
	}
}

func TestW5_SectionsAndHeadings(t *testing.T) {
	e := c14Env(t)
	body := u1Page(t, e)
	files := w5Section(t, body, "s-files")
	if !strings.Contains(files, `name="firm_name"`) || !strings.Contains(files, "AAM Backup uses this name in emails and reports.") {
		t.Error("Firm Name is not in Files To Back Up, or its hint is wrong")
	}
	if strings.Contains(w5Section(t, body, "s-reports"), `name="firm_name"`) {
		t.Error("Firm Name is still in Reports And Weekly Check")
	}
	adv := w5Section(t, body, "s-advanced")
	if n := strings.Count(adv, "<details"); n != 1 || strings.Contains(adv, "<details open") {
		t.Errorf("Advanced has %d fold-outs (want 1, closed)", n)
	}
	last := -1
	for _, h := range []string{"Financial Year", "Night Window", "Large Deletion Alert", "Stuck Copy", "Network", "Dashboard"} {
		i := strings.Index(adv, ">"+h+"</h3>")
		if i < 0 || i < last {
			t.Errorf("Advanced sub-heading %q missing or out of order", h)
		}
		last = i
	}
	for _, key := range []string{"fy.overlap_activate_on", "window.start", "guards.max_delete_percent", "rclone.no_output_minutes", "network.proxy", "dashboard.listen"} {
		if !strings.Contains(adv, `name="`+key+`"`) {
			t.Errorf("%s is not in Advanced", key)
		}
	}
	for _, key := range []string{"nas.versions_retention_days", "nas.wol.enabled", "nas.shutdown_after_backup"} {
		if !strings.Contains(w5Section(t, body, "s-nas"), `name="`+key+`"`) {
			t.Errorf("%s is not in the NAS section", key)
		}
	}
	// No doubled heading: a group that has the title of its section has a hidden heading.
	for _, bad := range []string{">NAS Backup<", ">Cloud Backup<", ">Firm<", ">Weekly Check And Reports<", ">Safety Limits<"} {
		if regexp.MustCompile(`<h[2-4][^>]*`+bad).MatchString(body) {
			t.Errorf("old heading %s is still on the page", bad)
		}
	}
	if strings.Contains(body, "Night window section") {
		t.Error("the NAS note names a section that does not exist")
	}
	for _, w := range []string{"Save Settings does not save this password. Press Save NAS Password.",
		"Save Settings does not save this password. Press Save App Password.",
		"Changes in fields marked Restart work after you press Restart AAM Backup."} {
		if !strings.Contains(body, w) {
			t.Errorf("the page lacks %q", w)
		}
	}
	// The Advanced fold-out opens when a field in it has a problem.
	rec := shSave(t, e, shWith(shForm(e.cur), "network.proxy", "ftp://x"))
	if !strings.Contains(w5Section(t, rec.Body.String(), "s-advanced"), "<details open>") {
		t.Error("Advanced is closed although a field in it has a problem")
	}
}
