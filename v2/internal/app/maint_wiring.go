package app

import (
	"context"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/core/fy"
	"aam/internal/core/target"
	"aam/internal/mail"
	"aam/internal/nas"
	"aam/internal/source"
	"aam/internal/winsys"
)

// composeSeams carries the test seams of compose. The zero value is the production wiring: the nas
// seams keep the app's own NAS wiring and the clock checker is clockcheck.New() (Google URLs, the
// production HTTP client). Tests set clock to a checker over an httptest server so that no test
// reaches the network.
//
// mailSend replaces the SMTP send function of the notifier (notify.Deps.Send); nil keeps mail.Send.
// cloud replaces the cloud target that compose would build with cloud.New; nil keeps the GCS target.
// diskFree is the free-space surface of the runner and of the nas target (unless nas.DiskFree is set);
// nil keeps the real Windows call. Tests set it so no result depends on the machine's disk.
type composeSeams struct {
	nas      nas.Deps
	clock    *clockcheck.Checker
	mailSend func(context.Context, mail.Settings, string, mail.Mail) mail.Result
	cloud    target.Target
	diskFree func(path string) (int64, error)
	// snapshots replaces the Windows VSS surface of the snapshot manager (nil = winsys.VSS, the real one).
	snapshots winsys.Snapshots
	// mono is the running-time clock of the clock watcher (nil = this process's monotonic clock). A lab
	// service passes lab.MonoFunc() through Options.Mono, paired with lab.NowFunc() (H2).
	mono func() time.Duration
	// sleep replaces the runner's waits between the connection tries of a NAS backup (nil = real time). A test
	// passes a sleep that moves its fake clock.
	sleep func(ctx context.Context, d time.Duration) error
}

// maintSourceFS is the production maint.MaintSourceFS: it creates FY folders with the source package
// (09 s6.9). It is stateless; the source path comes from the maintenance job's config.
type maintSourceFS struct{}

// CreateFYFolder creates one FY folder under parent (source.CreateFYFolder).
func (maintSourceFS) CreateFYFolder(parent string, f fy.FY, now time.Time) (source.CreateResult, error) {
	return source.CreateFYFolder(parent, f, now)
}
