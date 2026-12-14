package web

import (
	"strings"
	"testing"
)

// P298: the dashboard Reports card links to the Google Cloud console (fixed address) when a bucket is set.
func TestCloudConsoleLink(t *testing.T) {
	body, err := renderPage("status", statusPage{HasCloud: true, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{
		`href="https://console.cloud.google.com/storage/browser" target="_blank" rel="noopener noreferrer"`,
		"Open Cloud Storage In Google",
	} {
		if !strings.Contains(string(body), w) {
			t.Errorf("page lacks %q", w)
		}
	}
	body, err = renderPage("status", statusPage{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "Open Cloud Storage") {
		t.Error("link shown with no bucket")
	}
}
