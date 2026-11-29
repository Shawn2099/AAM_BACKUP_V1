package app

import (
	"time"

	"aam/internal/clockcheck"
	"aam/internal/core/fy"
	"aam/internal/nas"
	"aam/internal/source"
)

// composeSeams carries the test seams of compose. The zero value is the production wiring: the nas
// seams keep the app's own NAS wiring and the clock checker is clockcheck.New() (Google URLs, the
// production HTTP client). Tests set clock to a checker over an httptest server so that no test
// reaches the network.
type composeSeams struct {
	nas   nas.Deps
	clock *clockcheck.Checker
}

// maintSourceFS is the production maint.MaintSourceFS: it creates FY folders with the source package
// (09 s6.9). It is stateless; the source path comes from the maintenance job's config.
type maintSourceFS struct{}

// CreateFYFolder creates one FY folder under parent (source.CreateFYFolder).
func (maintSourceFS) CreateFYFolder(parent string, f fy.FY, now time.Time) (source.CreateResult, error) {
	return source.CreateFYFolder(parent, f, now)
}
