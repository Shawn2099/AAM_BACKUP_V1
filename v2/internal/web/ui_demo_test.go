package web

// A dashboard to try in a browser: the real server and pages over a temporary database with made-up backups.
// It is skipped unless AAM_UI_DEMO is a loopback address. AAM_UI_DEMO_STATE names a state of dsStates.
// Nothing is backed up and nothing outside temporary folders is written. Start it with tools\ui_demo.ps1.

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/sched"
	"aam/internal/core/target"
	"aam/internal/notify"
	"aam/internal/password"
	"aam/internal/setup"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
)

func TestUIDemoServer(t *testing.T) {
	addr := os.Getenv("AAM_UI_DEMO")
	if addr == "" {
		t.Skip("AAM_UI_DEMO is not set")
	}
	if host, _, err := net.SplitHostPort(addr); err != nil || host != "127.0.0.1" {
		t.Fatal("AAM_UI_DEMO must be 127.0.0.1:<port>")
	}
	name := os.Getenv("AAM_UI_DEMO_STATE")
	if name == "" {
		name = "d03_nas_failed"
	}
	var state *dsState
	var names []string
	for _, s := range dsStates() {
		if !s.now.IsZero() {
			continue // a fixed date: a browser would refuse the session cookie
		}
		names = append(names, s.name)
		if s.name == name {
			state = &s
		}
	}
	if state == nil {
		t.Fatalf("unknown state %q, choose one of %v", name, names)
	}

	now := time.Now()
	mode := state.mode
	if mode == "" {
		mode = "fy"
	}
	toml, _ := hstConfig(t, mode, !state.noNAS)
	env := tempenv.New(t, tempenv.Options{Now: now, ConfigTOML: toml})
	if err := env.Secrets.Create(); err != nil {
		t.Fatal(err)
	}
	// A short password that is easy to type. Only the demo accepts it: a real install needs PasswordMinLength.
	const demoPW = "innovizta"
	admin, err := password.Hash(demoPW, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	viewer := admin
	demoPeople(t, env.DB, now, admin, viewer)
	for _, tg := range targetNames(env.Config) {
		attBaseline(t, env, tg, now)
	}
	// AAM_UI_DEMO_INSTALLED_DAYS moves the install date back, so that a complete month exists and both monthly
	// report buttons are on (the default is 30 days: no complete month yet).
	installedDays := 30
	if v, err := strconv.Atoi(os.Getenv("AAM_UI_DEMO_INSTALLED_DAYS")); err == nil && v > 0 {
		installedDays = v
	}
	hstSetTime(t, env, store.KeyInstalledAt, now.Add(-time.Duration(installedDays)*24*time.Hour))
	state.seed(dsEnv{t: t, env: env, now: now})
	// File counts on the successful backups, so that the run page shows Files Copied and Files Deleted.
	hstSQL(t, env, "UPDATE runs SET files_transferred = 12 + (id * 7) % 90, bytes_transferred = (12 + (id * 7) % 90) * 183000, "+
		"files_deleted = id % 3 WHERE job = 'backup' AND status = 'SUCCESS' AND files_transferred IS NULL")
	// AAM_UI_DEMO_REPORT is waiting, sending, sent or notsent: the newest weekly report email run is in that state.
	if st := os.Getenv("AAM_UI_DEMO_REPORT"); st != "" {
		rr := attRun{vwRun: vwRun{Job: "weekly_report", Target: "", FY: "", Started: now.Add(-20 * time.Minute)}}
		switch st {
		case "waiting":
			rr.Status = "QUEUED"
		case "sending":
			rr.Status = "RUNNING"
		case "sent":
			rr.Status, rr.Detail = "SUCCESS", `{"report_recipients":2}`
		case "notsent":
			rr.Status, rr.Reason = "FAILED", "fault"
		default:
			t.Fatalf("AAM_UI_DEMO_REPORT: waiting, sending, sent or notsent")
		}
		attAddRun(t, env, rr)
	}

	cfg := *env.Config
	cfg.Dashboard.Listen = addr
	demoShapeConfig(t, &cfg, state.nas)
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cert, err := EnsureCert(env.Paths, now, intWebNames(), logger)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(ServerDeps{
		Paths:     env.Paths,
		Store:     env.DB,
		Config:    func() *config.Config { return &cfg },
		SetConfig: func(c *config.Config) { cfg = *c },
		Secrets:   env.Secrets,
		Runner:    demoRunnerOf(t, env, &cfg, now, logger),
		Jobs:      sched.Jobs,
		Restart:   func() error { return nil },
		// Made-up results, so that the two test buttons show their result page.
		CheckNow: func(context.Context) []setup.CheckResult {
			return []setup.CheckResult{
				{ID: "nas", State: "PASS", Message: "AAM Backup can read and write the NAS folder."},
				{ID: "gcs", State: "WARN", Message: "The demo does not contact the cloud.", Fix: "No action."},
			}
		},
		SendTestMail: func(context.Context) []setup.CheckResult {
			return []setup.CheckResult{{ID: "mail", State: "PASS", Message: "Demo: no email was sent."}}
		},
		Now:  time.Now,
		Log:  logger,
		Rand: rand.Reader,
	})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("demo files: %s\n", env.Paths.Root)
	fmt.Printf("\nOpen https://%s  (state %s)\nlog in as Admin:         %s\nlog in as User or Priya: %s\nPress Ctrl+C to stop.\n\n",
		addr, name, demoPW, demoPW)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := srv.Serve(ctx, cert); err != nil && ctx.Err() == nil {
		t.Fatal(err)
	}
}

// demoPeople seeds the Admin, two Users and some actions for the Audit Trail.
func demoPeople(t *testing.T, db *store.DB, now time.Time, adminHash, userHash string) {
	t.Helper()
	admin := seedUser(t, db, "Admin", roleAdmin, adminHash)
	user := seedUser(t, db, "User", roleViewer, userHash)
	priya := seedUser(t, db, "Priya", roleViewer, userHash)
	for _, a := range []struct {
		who            store.User
		ago            time.Duration
		action, target string
		detail         map[string]any
	}{
		{admin, 9 * 24 * time.Hour, auditSettings, "", map[string]any{"keys": []string{"cloud.schedule"}}},
		{priya, 50 * time.Hour, auditLogin, "", nil},
		{priya, 49 * time.Hour, auditRunBackup, "nas", nil},
		{user, 26 * time.Hour, auditLoginFail, "", nil},
		{user, 25 * time.Hour, auditDecision, "nas", map[string]any{"kind": "extend_final", "fy": "FY25-26"}},
		{admin, 5 * time.Hour, auditSecret, "smtp_password", nil},
		{priya, 3 * time.Hour, auditRunVerify, "cloud", nil},
		{priya, 2 * time.Hour, auditReportEm, "weekly", nil},
		{admin, time.Hour, auditLogin, "", nil},
	} {
		ev := store.Actor{Kind: store.ActorWeb, ID: a.who.ID, Name: a.who.Name, Role: a.who.Role}.Event(a.action, a.target, a.detail)
		ev.At = now.Add(-a.ago)
		if err := db.AppendAudit(context.Background(), ev); err != nil {
			t.Fatal(err)
		}
	}
}

// demoRunner is the runner of the demo server. A decision is applied by the real runner over the demo database,
// so its card changes as it does on a real install (the P2b "approved" card, or the card gone). The report email
// buttons queue a real report row, so that the page shows Waiting. A backup is not queued: nothing runs here.
type demoRunner struct {
	srvRunner
	real *runner.Runner
}

// demoRunnerOf builds the real runner over the demo database. It is never started: it only writes rows.
func demoRunnerOf(t *testing.T, env *tempenv.Env, cfg *config.Config, now time.Time, log *slog.Logger) *demoRunner {
	t.Helper()
	targets := map[string]target.Target{"cloud": nil}
	if cfg.NAS != nil {
		targets["nas"] = nil
	}
	real, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake, Store: env.DB, Targets: targets,
		Notify: notify.New(notify.Deps{DB: env.DB, Config: func() *config.Config { return cfg }, Paths: env.Paths, Now: time.Now}),
		Config: func() *config.Config { return cfg }, Paths: env.Paths, Now: time.Now, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &demoRunner{real: real}
}

func (r *demoRunner) Enqueue(ctx context.Context, m runner.ManualRequest) ([]runner.OccurrenceResult, error) {
	if m.Job == "weekly_report" || m.Job == "monthly_report" {
		return r.real.Enqueue(ctx, m)
	}
	return r.srvRunner.Enqueue(ctx, m)
}

func (r *demoRunner) ApplyDecision(ctx context.Context, q runner.DecisionRequest) (runner.ApplyResult, error) {
	return r.real.ApplyDecision(ctx, q)
}

// demoShapeConfig makes the demo config look like a real install. The source folder is a real, empty folder named
// Accounts (Settings checks that it exists; a made-up D:\ path would show a warning that a real install does not
// have). The schedules are the real defaults: the cloud and the NAS backup both start at 23:00, the first minute of
// the night window. A temporary folder is no network path, so the NAS path is a made-up one. nasSchedule overrides
// the NAS schedule ("off" or "manual") for a state.
func demoShapeConfig(t *testing.T, cfg *config.Config, nasSchedule string) {
	t.Helper()
	cfg.Source.Path = filepath.Join(t.TempDir(), "Accounts")
	if err := os.MkdirAll(cfg.Source.Path, 0o755); err != nil {
		t.Fatal(err)
	}
	def := config.Default()
	cfg.Cloud.Schedule, cfg.Cloud.MaxHours = def.Cloud.Schedule, def.Cloud.MaxHours
	if cfg.NAS != nil {
		nas := *cfg.NAS
		nd := config.DefaultNAS()
		nas.Schedule, nas.MaxHours = nd.Schedule, nd.MaxHours
		if nasSchedule != "" {
			nas.Schedule = nasSchedule
		}
		nas.Path = `\\nas\backups`
		cfg.NAS = &nas
	}
}
