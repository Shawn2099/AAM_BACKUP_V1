//go:build sim

package actors

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
)

// The settings driver of the operator (L20): a person opens Settings, changes one field and presses
// "Save settings". The page's form is posted back whole, as a browser does: every text field with its
// shown value and every ticked box as "on". Posting only the changed key would be wrong: the product reads
// an absent box as "off" (web/h_settings.go submittedValue), so the reports and other boxes would be
// switched off by the driver.

var (
	settingsFormRe = regexp.MustCompile(`(?s)<form method="post" action="/settings">(.*?)</form>`)
	inputRe        = regexp.MustCompile(`<input\b[^>]*>`)
	textareaRe     = regexp.MustCompile(`(?s)<textarea\b([^>]*)>(.*?)</textarea>`)
	attrRe         = regexp.MustCompile(`([a-zA-Z-]+)(?:="([^"]*)")?`)
)

func attrs(tag string) map[string]string {
	out := map[string]string{}
	for _, m := range attrRe.FindAllStringSubmatch(tag, -1) {
		out[strings.ToLower(m[1])] = html.UnescapeString(m[2])
	}
	return out
}

// SettingsForm parses the settings page's main form into the values a browser would post.
func SettingsForm(page string) (url.Values, error) {
	m := settingsFormRe.FindStringSubmatch(page)
	if m == nil {
		return nil, fmt.Errorf("settings page: no settings form")
	}
	form := m[1]
	v := url.Values{}
	for _, tag := range inputRe.FindAllString(form, -1) {
		a := attrs(strings.TrimSuffix(strings.TrimPrefix(tag, "<input"), ">"))
		name := a["name"]
		if name == "" {
			continue
		}
		switch strings.ToLower(a["type"]) {
		case "checkbox":
			if _, on := a["checked"]; on {
				v.Set(name, a["value"])
			}
		case "submit", "button", "file", "password":
		default:
			v.Set(name, a["value"])
		}
	}
	for _, t := range textareaRe.FindAllStringSubmatch(form, -1) {
		if name := attrs(t[1])["name"]; name != "" {
			v.Set(name, html.UnescapeString(t[2]))
		}
	}
	if len(v) == 0 {
		return nil, fmt.Errorf("settings page: the form has no fields")
	}
	return v, nil
}

// SetField changes one field of a parsed form. A box takes "on" or "off"; the key must be on the page.
func SetField(form url.Values, page, key, value string) error {
	if !strings.Contains(page, `name="`+key+`"`) {
		return fmt.Errorf("settings page has no field %q", key)
	}
	if strings.Contains(page, `type="checkbox" name="`+key+`"`) {
		if value == "on" || value == "true" {
			form.Set(key, "on")
		} else {
			form.Del(key)
		}
		return nil
	}
	form.Set(key, value)
	return nil
}
