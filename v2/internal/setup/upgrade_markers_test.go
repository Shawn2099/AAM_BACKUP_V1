package setup

import (
	"os"
	"strings"
	"testing"
)

// aam.iss searches the install report for these two phrases to pick the result text. Only the two result
// lines (NewVersionNotRunning, SameVersionNotRunning) may hold them. A step text with a phrase makes the
// installer show the wrong result.
func TestUpgradeStepTextsNeverHoldInstallerMarkers(t *testing.T) {
	b, err := os.ReadFile("upgrade.go")
	if err != nil {
		t.Fatal(err)
	}
	markers := []string{"Setup installed the previous version again", "Setup did not swap any file"}
	for i, line := range strings.Split(string(b), "\n") {
		for _, m := range markers {
			if strings.Contains(line, m) && !strings.Contains(line, "NotRunning") {
				t.Errorf("upgrade.go:%d holds the installer marker %q outside the two result lines", i+1, m)
			}
		}
	}
	if !strings.Contains(NewVersionNotRunning, markers[0]) || !strings.Contains(SameVersionNotRunning, markers[1]) {
		t.Error("a result line lost its installer marker phrase")
	}
	if strings.Contains(NewVersionNotRunning, markers[1]) || strings.Contains(SameVersionNotRunning, markers[0]) {
		t.Error("the two result lines must not hold each other's marker")
	}
}
