package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/core/schedule"
	"aam/internal/report"
	"aam/internal/store"
	"aam/internal/web"
)

func cmdStatus(env Env, args []string) int {
	fs := newVerbFlags(env, "status")
	if err := parseFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(env.Stderr, "unexpected arguments: %v\n", fs.Args())
		return ExitUsage
	}

	cfg, _, err := config.LoadAndValidate(env.Paths.Config(), config.DefaultEnv())
	if err != nil {
		fmt.Fprintf(env.Stderr, "AAM Backup cannot use the settings: %v\n", err)
		return ExitConfig
	}

	db, _, err := store.Open(context.Background(), store.OpenOptions{
		Mode: store.ModeTool,
		Root: env.Paths.Root,
		Now:  env.Now,
	})
	if err != nil {
		if errors.Is(err, store.ErrReaderVersion) {
			fmt.Fprintln(env.Stderr, "The database needs a newer version of AAM Backup. Use the installer of the newer version.")
			return ExitDBNewer
		}
		fmt.Fprintf(env.Stderr, "AAM Backup cannot open the database: %v\n", err)
		return ExitFail
	}
	defer db.Close()

	uv, _ := db.UserVersion(context.Background())
	fmt.Fprintf(env.Stdout, "DB schema version: %d\n", uv)
	if lines, err := web.StatusLines(context.Background(), db, cfg, env.Now()); err != nil {
		fmt.Fprintf(env.Stdout, "Am I protected? unknown (%v)\n", err)
	} else {
		for _, l := range lines {
			fmt.Fprintln(env.Stdout, l)
		}
	}
	writeDestinations(context.Background(), env, db, cfg)
	return ExitOK
}

// writeDestinations prints one block per destination (P212, read-only): enabled, manual or off; the last backup
// run (scheduled time, status, end); the next due time; the number of open incidents.
func writeDestinations(ctx context.Context, env Env, db *store.DB, cfg *config.Config) {
	now := env.Now()
	for _, t := range report.TargetNames(cfg) {
		spec := cfg.Cloud.Schedule
		if t == "nas" && cfg.NAS != nil {
			spec = cfg.NAS.Schedule
		}
		state := "enabled (" + spec + ")"
		next := "none"
		switch schedule.DestModeOf(spec) {
		case schedule.ModeManual:
			state, next = "manual", "none (manual: use Run Backup Now)"
		case schedule.ModeOff:
			state, next = "off", "none (off)"
		default:
			if sp, err := schedule.Parse(spec); err == nil {
				next = schedule.Next(sp, now).Format("2006-01-02 15:04 MST")
			}
		}
		last := "none yet"
		job, tt := "backup", t
		if rs, err := db.ListRuns(ctx, store.RunFilter{Job: &job, Target: &tt, Limit: 1}); err == nil && len(rs) > 0 {
			r := rs[0]
			ended := "not ended"
			if r.EndedAt != nil {
				ended = "ended " + r.EndedAt.In(buildinfo.IST()).Format("2006-01-02 15:04 MST")
			}
			last = fmt.Sprintf("%s (%s), scheduled %s, %s", r.Status, r.Trigger,
				r.ScheduledFor.In(buildinfo.IST()).Format("2006-01-02 15:04 MST"), ended)
		}
		open := "unknown"
		if inc, err := db.OpenIncidents(ctx, &tt); err == nil {
			open = fmt.Sprint(len(inc))
		}
		fmt.Fprintf(env.Stdout, "%s: %s\n  last run: %s\n  next backup: %s\n  open problems: %s\n", t, state, last, next, open)
	}
}
