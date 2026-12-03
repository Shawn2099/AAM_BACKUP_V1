package app

import (
	"context"
	"testing"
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
	// timeOps replaces the domain role reader and the two time actions of the clock watcher. Nil keeps the
	// real Windows ones (winsys.TimeQuery) only when clock is nil too (production); a test that sets clock and
	// not timeOps gets no role reader, so the watcher treats the machine as a domain controller and never starts
	// the time service or resyncs the test machine's clock (P171).
	timeOps *timeOps
}

// timeOps is the clock watcher's Windows surface (P166 (5), P171).
type timeOps struct {
	isDC   func(ctx context.Context) (bool, error)
	start  func(ctx context.Context) error
	resync func(ctx context.Context) error
	settle time.Duration // the wait after a resync; zero keeps clockwatch.DefaultSyncSettle
}

// timeOpsFor picks the clock watcher's Windows surface for compose (see composeSeams.timeOps). Inside a test
// binary (testing.Testing) the real actions are never used unless a test passes them as timeOps: a test that
// composes the production way (New, Execute) must not start the time service or resync the machine.
func timeOpsFor(s composeSeams) timeOps {
	switch {
	case s.timeOps != nil:
		return *s.timeOps
	case s.clock != nil, testing.Testing():
		return timeOps{}
	}
	return realTimeOps()
}

// realTimeOps is the production surface: winsys reads the domain role and runs the two time actions.
func realTimeOps() timeOps {
	q := winsys.TimeQuery{}
	return timeOps{isDC: q.IsDomainController, start: q.StartTimeService, resync: q.Resync}
}

// maintSourceFS is the production maint.MaintSourceFS: it creates FY folders with the source package
// (09 s6.9). It is stateless; the source path comes from the maintenance job's config.
type maintSourceFS struct{}

// CreateFYFolder creates one FY folder under parent (source.CreateFYFolder).
func (maintSourceFS) CreateFYFolder(parent string, f fy.FY, now time.Time) (source.CreateResult, error) {
	return source.CreateFYFolder(parent, f, now)
}
