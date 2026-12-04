package app

// Test-only hooks for the external test package app_test.

// DisableRestartGuard turns the dashboard's just-started restart guard (R1) off until the test ends, for tests that
// press Restart seconds after the service started.
func DisableRestartGuard(t interface{ Cleanup(func()) }) {
	restartGuardOff = true
	t.Cleanup(func() { restartGuardOff = false })
}
