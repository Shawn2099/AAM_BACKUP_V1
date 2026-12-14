package web

import (
	"strings"
	"testing"
)

// W10 click-through fixes of the Settings page text.

// The 409 sentence names the fields by their label on the page, never by the config key.
func TestSettingsBusyLineUsesLabels(t *testing.T) {
	line := settingsBusyLine(nil, []string{"nas.path", "guards.max_delete_percent"})
	if strings.Contains(line, "nas.path") || strings.Contains(line, "guards.") {
		t.Errorf("busy line shows a config key: %q", line)
	}
	if !strings.Contains(line, "NAS Folder Path") {
		t.Errorf("busy line does not name the field label: %q", line)
	}
}

// "Look At These Settings": a message that starts with the field label and a colon does not say the label twice.
func TestLookLineLabelNotSaidTwice(t *testing.T) {
	got := lookLine("source.path", "Source folder: this folder does not exist. Check the path or make the folder.")
	want := "Files To Back Up > Source Folder: this folder does not exist. Check the path or make the folder."
	if got != want {
		t.Errorf("lookLine = %q, want %q", got, want)
	}
}
