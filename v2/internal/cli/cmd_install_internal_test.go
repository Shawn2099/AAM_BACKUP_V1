package cli

import (
	"testing"

	"aam/internal/setup"
)

// TestInstallAnswersRequiredIsUsage: a first install without --answers exits with the CLI's usage code.
func TestInstallAnswersRequiredIsUsage(t *testing.T) {
	if setup.ExitAnswersRequired != ExitUsage {
		t.Fatalf("setup.ExitAnswersRequired = %d, want ExitUsage %d", setup.ExitAnswersRequired, ExitUsage)
	}
}
