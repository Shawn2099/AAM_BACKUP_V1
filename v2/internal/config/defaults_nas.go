package config

// DefaultNAS returns the [nas] table's defaults (path, user name and wake settings empty). The installer's
// answers file starts from it, so it can never drift from config's own defaults.
func DefaultNAS() NAS { return defaultNAS() }
