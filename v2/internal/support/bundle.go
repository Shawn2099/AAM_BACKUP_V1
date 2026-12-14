// Package support builds the owner/support zip of spec 24 ("aam support-bundle"). The zip is for the owner and
// support only and is never attached to alert mail. Build reads what it is given and writes only the zip: it never
// repairs, moves or creates the database or config it examines (the caller opens the DB in store.ModeTool).
package support

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/config"
	"aam/internal/doctor"
	"aam/internal/paths"
	"aam/internal/rclone"
	"aam/internal/store"
	"aam/internal/winsys"
)

// Bundle limits (spec 24 s8). SupportBundleMaxBytes and SupportBundleFileTail are PROPOSED-ADD in spec 03 s8/s9.
const (
	// SupportBundleDays is the number of IST days, today included, whose app and watchdog logs are bundled.
	SupportBundleDays = 7
	// SupportBundleRunFolders is the least number of newest run folders bundled (F27).
	SupportBundleRunFolders = 10
	// SupportBundleRunDays: every run folder of the newest this many run days is bundled, even past
	// SupportBundleRunFolders, so a night with three year passes and two destinations is whole (F27).
	SupportBundleRunDays = 3
	// SupportBundleTraceTail is the most bytes kept from one flow-trace day (F1).
	SupportBundleTraceTail = 1 << 20
	// supportNotifRows, supportAuditRows and supportChangeRows are the newest rows of the history tables.
	supportNotifRows  = 500
	supportAuditRows  = 500
	supportChangeRows = 200
	// supportIncidentDays is how far back incidents_recent.json goes.
	supportIncidentDays = 30
	supportEventLogRows = 200
	// SupportBundleMaxBytes caps the sum of entry sizes after redaction (spec 24 s6 step 5).
	SupportBundleMaxBytes = 25 << 20
	// SupportBundleFileTail is the most bytes kept from one oversized file (spec 24 s6 step 5).
	SupportBundleFileTail = 2 << 20
)

const (
	supportRunRows       = 200 // runs_recent.json rows
	supportRunFolderRows = 600 // the window of run rows searched for run folders (3 days of 3 passes x 2 destinations fit)
	supportRcloneTimeout = 30 * time.Second
	supportDoctorTimeout = 2 * time.Minute
	supportMinNeedle     = 8 // shorter secret values are not scrubbed (too many false hits)
	redactedText         = "<redacted>"
	secretUnreadable     = "unreadable (AAM-SYS-14)"
)

// secretNames are the secret names listed in secrets.txt (values never written).
var secretNames = []string{"gcs_key_json", "nas_password", "session_key", "smtp_password"}

// secretKeyWords mark a config or settings key as secret-like (case-insensitive substring match).
var secretKeyWords = []string{"password", "passwd", "secret", "token", "session_key", "gcs_key", "private_key", "api_key", "_hash", "proxy"}

var (
	logNameRe      = regexp.MustCompile(`^(aam|watchdog)-(\d{4}-\d{2}-\d{2})\.jsonl$`)
	traceNameRe    = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\.jsonl$`)
	crashNameRe    = regexp.MustCompile(`^crash-(\d{4}-\d{2}-\d{2})-\d{6}-\d+\.txt$`)
	dayDirRe       = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	healthcheckRe  = regexp.MustCompile(`^(\s*healthcheck_url\s*=\s*)(["'])(https?://[^/"'\s]+)[^"']*(["'])`)
	pemBlockRe     = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)
	pemOpenRe      = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[^\r\n]*`)
	redactedBytes  = []byte(redactedText)
	errNoProvider  = errors.New("not configured")
	errNoSecrets   = errors.New("no secrets source configured")
	errNoDatastore = errors.New("no store configured")
)

// Options configures Build (spec 24 s3).
type Options struct {
	OutDir      string // "" = paths.SupportDir()
	NoFileNames bool   // skip every entry that lists client file or folder names (spec 24 s6 step 3.9)
}

// Env supplies everything Build reads (spec 24 s3). A nil function is reported in manifest.txt and skipped.
// Build closes the database handle returned by Store.
type Env struct {
	Paths         paths.Paths
	Now           func() time.Time
	Doctor        func(ctx context.Context) []doctor.Check
	Secrets       func() (map[string]string, error)
	Store         func(ctx context.Context) (*store.DB, error)
	RcloneVersion func(ctx context.Context) (string, error)
	// EventLog returns the newest AAM Application Event Log entries as text (winsys.ReadEventLog). Nil: noted.
	EventLog func(ctx context.Context, max int) (string, error)
	Log      *slog.Logger
}

// gcsKeyFile holds the fields of a service-account key that Build needs (client_email is shown, the rest scrubbed).
type gcsKeyFile struct {
	ClientEmail  string `json:"client_email"`
	PrivateKey   string `json:"private_key"`
	PrivateKeyID string `json:"private_key_id"`
}

// Build writes the support zip and returns its path (spec 24 s3, s6). The zip is written to a .tmp file and renamed
// at the end; on failure the .tmp file is removed and no final zip is left behind.
func Build(ctx context.Context, e Env, o Options) (path string, err error) {
	now := time.Now()
	if e.Now != nil {
		now = e.Now()
	}
	logger := e.Log
	if logger == nil {
		logger = applog.Discard()
	}
	outDir := o.OutDir
	if outDir == "" {
		outDir = e.Paths.SupportDir()
	}
	name := filepath.Base(e.Paths.SupportZip(now))
	final := filepath.Join(outDir, name)
	tmp := final + ".tmp"

	if mkErr := os.MkdirAll(outDir, 0o750); mkErr != nil {
		return "", fmt.Errorf("support: create %s: %w", outDir, mkErr)
	}
	if _, statErr := os.Lstat(final); statErr == nil {
		return "", fmt.Errorf("support: %s already exists", final)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return "", fmt.Errorf("support: stat %s: %w", final, statErr)
	}

	// Inputs come first: the database settings and the secret values decide what the scrubber removes.
	var notes []string
	db, dbErr := openDB(ctx, e.Store)
	if db != nil {
		defer func() { _ = db.Close() }()
	}
	var settings map[string]string
	if dbErr != nil {
		notes = append(notes, "database: aam.db unavailable: "+dbErr.Error())
	} else if s, sErr := db.SettingsWithPrefix(ctx, ""); sErr != nil {
		notes = append(notes, "database: AAM Backup cannot read the settings: "+sErr.Error())
	} else {
		settings = s
	}
	secrets, secErr := readSecrets(e.Secrets)
	if secErr != nil {
		notes = append(notes, "secrets: AAM Backup has no list of secrets to remove: "+secErr.Error())
	}
	sc := newScrubber(scrubValues(secrets, settings))

	f, createErr := os.Create(tmp)
	if createErr != nil {
		return "", fmt.Errorf("support: create %s: %w", tmp, createErr)
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			path = ""
		}
	}()

	w := &bundleWriter{zw: zip.NewWriter(f), mtime: now, sc: sc, noFileNames: o.NoFileNames, notes: notes}
	writeContent(ctx, w, e, now, db, settings, secrets, secErr)
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = w.finish(now, name); err != nil {
		return "", err
	}
	if err = w.zw.Close(); err != nil {
		return "", fmt.Errorf("support: close zip: %w", err)
	}
	if err = f.Sync(); err != nil {
		return "", fmt.Errorf("support: sync %s: %w", tmp, err)
	}
	if err = f.Close(); err != nil {
		return "", fmt.Errorf("support: close %s: %w", tmp, err)
	}
	if err = os.Rename(tmp, final); err != nil {
		return "", fmt.Errorf("support: rename %s: %w", tmp, err)
	}
	var size int64
	if fi, statErr := os.Stat(final); statErr == nil {
		size = fi.Size()
	}
	logger.Info("support bundle written", applog.KeyEvent, "support_bundle", "path", final, "bytes", size)
	return final, nil
}

// writeContent adds the entries of spec 24 s6 step 3 in priority order. manifest.txt is written by finish.
func writeContent(ctx context.Context, w *bundleWriter, e Env, now time.Time, db *store.DB,
	settings, secrets map[string]string, secErr error) {
	w.add("versions.txt", versionsText(ctx, e), false)
	addDoctor(ctx, w, e.Doctor)
	w.addConfig("config.toml", e.Paths.Config())
	w.addConfig("config.toml.bak", e.Paths.ConfigBak())
	w.add("secrets.txt", secretsText(secrets, secErr), false)
	if settings != nil {
		w.add("settings.json", settingsJSON(settings), false)
	} else {
		w.note("settings.json: not included (AAM Backup did not read the settings)")
	}
	if db != nil {
		runs, rErr := db.ListRuns(ctx, store.RunFilter{Limit: supportRunRows})
		if rErr != nil {
			w.note("database: runs_recent.json is not available: " + rErr.Error())
		} else {
			if runs == nil {
				runs = []store.Run{}
			}
			// A10: a row's detail_json names skipped files, unsupported names and deletion folders.
			names := false
			for i := range runs {
				names = names || runs[i].DetailJSON != ""
				if w.noFileNames && runs[i].DetailJSON != "" {
					runs[i].DetailJSON = ""
				}
			}
			w.addDetailJSON("runs_recent.json", runs, names)
		}
		incidents, iErr := db.OpenIncidents(ctx, nil)
		if iErr != nil {
			w.note("database: incidents_open.json is not available: " + iErr.Error())
		} else {
			if incidents == nil {
				incidents = []store.Incident{}
			}
			// A10: an incident's detail holds its mail vars, among them the locked or unsupported paths.
			names := false
			for i := range incidents {
				names = names || incidents[i].DetailJSON != ""
				if w.noFileNames && incidents[i].DetailJSON != "" {
					incidents[i].DetailJSON = ""
				}
			}
			w.addDetailJSON("incidents_open.json", incidents, names)
		}
		addHistory(ctx, w, db, now)
	} else {
		w.note("runs_recent.json, incidents_open.json, incidents_recent.json, notifications_recent.json, config_changes.json, audit_recent.json, skipped_paths.json: not included (there is no database)")
	}
	w.addPlainFile("run/heartbeat", e.Paths.Heartbeat())
	w.addPlainFile("run/watchdog_state.json", e.Paths.WatchdogState())
	addEventLog(ctx, w, e.EventLog)
	w.addTrace(now, e.Paths.TraceDir())
	w.addLogs(now, e.Paths.LogsDir())
	folders, note := newestRunFolders(ctx, db, e.Paths.RunLogsDir())
	if note != "" {
		w.note(note)
	}
	for _, rf := range folders {
		w.addRunFolder(rf)
	}
}

// ---------------------------------------------------------------------------
// bundle writer: entries, size cap, manifest
// ---------------------------------------------------------------------------

type entryRec struct {
	name string
	size int64
}

// bundleWriter writes scrubbed entries into the zip, enforces the size cap and records the manifest facts.
type bundleWriter struct {
	zw            *zip.Writer
	mtime         time.Time
	sc            *scrubber
	noFileNames   bool
	written       int64
	entries       []entryRec
	events        []string // "name: skipped: size cap", "name: truncated, ...", file-name skips
	notes         []string // other failures and absences
	namesIncluded bool     // an entry that lists client file or folder names is in the zip
	err           error
}

func (w *bundleWriter) note(s string) {
	w.notes = append(w.notes, s)
}

// add scrubs data and writes it unless it would push the bundle past SupportBundleMaxBytes (then it is skipped).
func (w *bundleWriter) add(name string, data []byte, carriesNames bool) {
	if w.err != nil {
		return
	}
	data = w.sc.apply(data)
	if w.written+int64(len(data)) > SupportBundleMaxBytes {
		w.events = append(w.events, name+": skipped: size cap")
		return
	}
	w.zipEntry(name, data)
	if w.err != nil {
		return
	}
	w.written += int64(len(data))
	if carriesNames {
		w.namesIncluded = true
	}
}

func (w *bundleWriter) addJSON(name string, v any) {
	js, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		w.note(name + ": not written: " + err.Error())
		return
	}
	w.add(name, append(js, '\n'), false)
}

// addDetailJSON adds a database listing whose rows carry detail_json (A10). With NoFileNames the caller has
// emptied every detail and the drop is listed in the manifest; otherwise a non-empty detail counts as names.
func (w *bundleWriter) addDetailJSON(name string, v any, hadDetail bool) {
	js, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		w.note(name + ": not written: " + err.Error())
		return
	}
	if w.noFileNames && hadDetail {
		w.events = append(w.events, name+": detail_json left out: file names")
	}
	w.add(name, append(js, '\n'), hadDetail && !w.noFileNames)
}

// zipEntry writes already scrubbed bytes as one Deflate entry and records its size.
func (w *bundleWriter) zipEntry(name string, data []byte) {
	if w.err != nil {
		return
	}
	fw, err := w.zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: w.mtime})
	if err != nil {
		w.err = fmt.Errorf("support: zip entry %s: %w", name, err)
		return
	}
	if _, err := fw.Write(data); err != nil {
		w.err = fmt.Errorf("support: write entry %s: %w", name, err)
		return
	}
	w.entries = append(w.entries, entryRec{name: name, size: int64(len(data))})
}

// finish writes manifest.txt as the last entry. It is not counted against the cap: it must always be present.
func (w *bundleWriter) finish(now time.Time, bundle string) error {
	if w.err != nil {
		return w.err
	}
	var b strings.Builder
	b.WriteString("AAM Backup support bundle: list of files\n")
	fmt.Fprintf(&b, "created: %s\n", buildinfo.TS(now))
	fmt.Fprintf(&b, "bundle: %s\n", bundle)
	fmt.Fprintf(&b, "build: %s\n", buildinfo.String())
	b.WriteString("\nfiles (name, size after AAM Backup removes secrets):\n")
	for _, en := range w.entries {
		fmt.Fprintf(&b, "  %s  %d bytes\n", en.name, en.size)
	}
	b.WriteString("\nfiles not included or cut short:\n")
	writeLines(&b, w.events)
	b.WriteString("\nnotes:\n")
	writeLines(&b, w.notes)
	fmt.Fprintf(&b, "\ncontains_client_file_names: %s\n", yesNo(w.namesIncluded))
	w.zipEntry("manifest.txt", w.sc.apply([]byte(b.String())))
	return w.err
}

func writeLines(b *strings.Builder, lines []string) {
	if len(lines) == 0 {
		b.WriteString("  none\n")
		return
	}
	for _, l := range lines {
		b.WriteString("  " + l + "\n")
	}
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// ---------------------------------------------------------------------------
// sources
// ---------------------------------------------------------------------------

type guardResult[T any] struct {
	v   T
	err error
}

// guard runs fn with a time limit and turns a panic into an error (spec 24 s6 step 3.3 and 3.2).
func guard[T any](ctx context.Context, limit time.Duration, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	done := make(chan guardResult[T], 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- guardResult[T]{err: fmt.Errorf("panic: %v", r)}
			}
		}()
		v, err := fn(cctx)
		done <- guardResult[T]{v: v, err: err}
	}()
	select {
	case r := <-done:
		return r.v, r.err
	case <-cctx.Done():
		return zero, fmt.Errorf("no answer within %s: %w", limit, cctx.Err())
	}
}

func versionsText(ctx context.Context, e Env) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "aam: %s\n", buildinfo.String())
	fmt.Fprintf(&b, "version: %s\n", buildinfo.Version)
	fmt.Fprintf(&b, "commit: %s\n", buildinfo.Commit)
	fmt.Fprintf(&b, "build_date: %s\n", buildinfo.BuildDate)
	fmt.Fprintf(&b, "go: %s\n", runtime.Version())
	fmt.Fprintf(&b, "platform: %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&b, "rclone_pinned: %s\n", rclone.RcloneVersion)
	out, rErr := "", errNoProvider
	if e.RcloneVersion != nil {
		out, rErr = guard(ctx, supportRcloneTimeout, e.RcloneVersion)
	}
	if rErr != nil {
		fmt.Fprintf(&b, "rclone_version_output: error: %s\n", rErr)
	} else {
		fmt.Fprintf(&b, "rclone_version_output: %s\n", strings.TrimSpace(out))
	}
	fmt.Fprintf(&b, "os: %s\n", winsys.OSVersion())
	if machine, _, cErr := winsys.ComputerNames(); cErr != nil {
		fmt.Fprintf(&b, "machine: error: %s\n", cErr)
	} else {
		fmt.Fprintf(&b, "machine: %s\n", machine)
	}
	return []byte(b.String())
}

func addDoctor(ctx context.Context, w *bundleWriter, fn func(context.Context) []doctor.Check) {
	var checks []doctor.Check
	var err error
	if fn == nil {
		err = errNoProvider
	} else {
		checks, err = guard(ctx, supportDoctorTimeout, func(c context.Context) ([]doctor.Check, error) {
			return fn(c), nil
		})
	}
	var txt bytes.Buffer
	if err != nil {
		fmt.Fprintf(&txt, "doctor: %s\n", err)
	}
	for _, c := range checks {
		txt.WriteString(doctor.FormatLine(c))
		txt.WriteByte('\n')
	}
	w.add("doctor.txt", txt.Bytes(), false)

	var js []byte
	if err != nil {
		js, _ = json.MarshalIndent(map[string]string{"error": err.Error()}, "", "  ")
	} else {
		if checks == nil {
			checks = []doctor.Check{}
		}
		js, _ = json.MarshalIndent(checks, "", "  ")
	}
	w.add("doctor.json", append(js, '\n'), false)
}

// addConfig includes a config file redacted line by line (spec 24 s6.1). An invalid file is still included.
func (w *bundleWriter) addConfig(name, path string) {
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		w.note(name + ": missing")
	case err != nil:
		w.note(name + ": unreadable: " + err.Error())
	default:
		w.add(name, []byte(redactConfig(string(data))), false)
	}
}

// redactConfig replaces the values of secret-like keys with "<redacted>" and reduces healthcheck_url to
// scheme, host and <redacted>. Every other line is unchanged. It works on invalid TOML too.
func redactConfig(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		cr := ""
		body := line
		if strings.HasSuffix(body, "\r") {
			cr = "\r"
			body = strings.TrimSuffix(body, "\r")
		}
		body = healthcheckRe.ReplaceAllString(body, "${1}${2}${3}/<redacted>${4}")
		if idx := strings.Index(body, "="); idx >= 0 {
			key := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(body[:idx]), "#"))
			if key != "healthcheck_url" && isSecretKey(key) {
				body = strings.TrimRight(body[:idx], " \t") + ` = "<redacted>"`
			}
		}
		lines[i] = body + cr
	}
	return strings.Join(lines, "\n")
}

func secretsText(secrets map[string]string, secErr error) []byte {
	var b strings.Builder
	if secErr != nil {
		b.WriteString("all secrets: " + secretUnreadable + "\n")
		return []byte(b.String())
	}
	for _, name := range secretNames {
		fmt.Fprintf(&b, "%-14s %s\n", name, stateOf(secrets[name]))
	}
	if raw := secrets["gcs_key_json"]; raw != "" {
		var k gcsKeyFile
		if err := json.Unmarshal([]byte(raw), &k); err != nil {
			b.WriteString("gcs_key_json client_email: unreadable\n")
		} else {
			fmt.Fprintf(&b, "gcs_key_json client_email: %s\n", k.ClientEmail)
		}
	}
	return []byte(b.String())
}

// settingsJSON writes every setting. Secret-like keys (admin_hash, viewer_hash, ...) show only set or not set.
func settingsJSON(settings map[string]string) []byte {
	out := make(map[string]string, len(settings))
	for k, v := range settings {
		if isSecretKey(k) {
			out[k] = stateOf(v)
		} else {
			out[k] = v
		}
	}
	js, _ := json.MarshalIndent(out, "", "  ")
	return append(js, '\n')
}

// addLogs includes the app and watchdog logs of the newest SupportBundleDays IST days, newest first. A log larger
// than SupportBundleFileTail is replaced by its last SupportBundleFileTail bytes behind a header line.
func (w *bundleWriter) addLogs(now time.Time, dir string) {
	listing, err := os.ReadDir(dir)
	if err != nil {
		w.note("logs: " + err.Error())
		return
	}
	today := now.In(buildinfo.IST())
	days := map[string]bool{}
	for back := 0; back < SupportBundleDays; back++ {
		days[today.AddDate(0, 0, -back).Format("2006-01-02")] = true
	}
	type logFile struct{ name, day string }
	var logs []logFile
	for _, de := range listing {
		if de.IsDir() {
			continue
		}
		m := logNameRe.FindStringSubmatch(de.Name())
		if m == nil || !days[m[2]] {
			continue
		}
		logs = append(logs, logFile{name: de.Name(), day: m[2]})
	}
	sort.Slice(logs, func(i, j int) bool {
		if logs[i].day != logs[j].day {
			return logs[i].day > logs[j].day
		}
		return logs[i].name < logs[j].name
	})
	for _, lf := range logs {
		entry := "logs/" + lf.name
		data, size, rErr := readTail(filepath.Join(dir, lf.name), SupportBundleFileTail)
		if rErr != nil {
			w.note(entry + ": unreadable: " + rErr.Error())
			continue
		}
		if size > SupportBundleFileTail {
			header := fmt.Sprintf("...truncated, original size %d bytes\n", size)
			data = append([]byte(header), data...)
			w.events = append(w.events, fmt.Sprintf("%s: truncated, original size %d bytes", entry, size))
		}
		w.add(entry, data, false)
	}
	// F7: what a Go crash printed (crash-<stamp>.txt), for the same days.
	w.addDatedFiles(now, dir, "logs/", crashNameRe, SupportBundleFileTail, nil)
}

// readTail returns the last limit bytes of a file and the file size.
func readTail(path string, limit int64) ([]byte, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	size := fi.Size()
	start := int64(0)
	if size > limit {
		start = size - limit
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, 0, err
	}
	data := make([]byte, size-start)
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, 0, err
	}
	return data, size, nil
}

// runFolder is one run folder: its zip name prefix (run_logs/<day>/<leaf>) and its absolute directory.
type runFolder struct {
	prefix string
	dir    string
}

// newestRunFolders picks the newest SupportBundleRunFolders folders: by row id when the database answers, else by
// folder name. The returned note (may be empty) explains a fallback.
func newestRunFolders(ctx context.Context, db *store.DB, runLogsDir string) ([]runFolder, string) {
	note := ""
	if db != nil {
		runs, err := db.ListRuns(ctx, store.RunFilter{Limit: supportRunFolderRows})
		if err == nil {
			// Newest first. Every folder of the newest SupportBundleRunDays run days is taken (F27), and at least
			// SupportBundleRunFolders folders.
			var out []runFolder
			days := map[string]bool{}
			for _, r := range runs {
				if r.RunDir == nil || *r.RunDir == "" {
					continue
				}
				dir := filepath.Clean(*r.RunDir)
				if fi, sErr := os.Stat(dir); sErr != nil || !fi.IsDir() {
					continue
				}
				day := filepath.Base(filepath.Dir(dir))
				if !days[day] && len(days) < SupportBundleRunDays {
					days[day] = true
				}
				if !days[day] && len(out) >= SupportBundleRunFolders {
					continue
				}
				out = append(out, runFolder{
					prefix: "run_logs/" + day + "/" + filepath.Base(dir),
					dir:    dir,
				})
			}
			return out, ""
		}
		note = "database: run folders taken by name (runs query failed: " + err.Error() + ")"
	} else {
		note = "database: run folders taken by name (no database)"
	}

	days, err := os.ReadDir(runLogsDir)
	if err != nil {
		return nil, "run_logs: " + err.Error()
	}
	var cands []runFolder
	for _, d := range days {
		if !d.IsDir() || !dayDirRe.MatchString(d.Name()) {
			continue
		}
		leaves, lErr := os.ReadDir(filepath.Join(runLogsDir, d.Name()))
		if lErr != nil {
			continue
		}
		for _, l := range leaves {
			if l.IsDir() {
				cands = append(cands, runFolder{
					prefix: "run_logs/" + d.Name() + "/" + l.Name(),
					dir:    filepath.Join(runLogsDir, d.Name(), l.Name()),
				})
			}
		}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].prefix > cands[j].prefix })
	if len(cands) > SupportBundleRunFolders {
		cands = cands[:SupportBundleRunFolders]
	}
	return cands, note
}

func (w *bundleWriter) addRunFolder(rf runFolder) {
	walkErr := filepath.WalkDir(rf.dir, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			w.note(p + ": " + werr.Error())
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, rErr := filepath.Rel(rf.dir, p)
		if rErr != nil {
			w.note(p + ": " + rErr.Error())
			return nil
		}
		w.addRunFile(rf.prefix+"/"+filepath.ToSlash(rel), p)
		return nil
	})
	if walkErr != nil {
		w.note(rf.prefix + ": " + walkErr.Error())
	}
}

// addRunFile adds one file of a run folder. With NoFileNames, client file names are left out (spec 24 s6 step 3.9).
func (w *bundleWriter) addRunFile(name, abs string) {
	base := filepath.Base(abs)
	if w.noFileNames && isClientNameFile(base) {
		w.events = append(w.events, name+": skipped: file names")
		return
	}
	fi, err := os.Stat(abs)
	if err != nil {
		w.note(name + ": " + err.Error())
		return
	}
	if fi.Size() > SupportBundleMaxBytes {
		w.events = append(w.events, name+": skipped: size cap")
		return
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		w.note(name + ": unreadable: " + err.Error())
		return
	}
	names := isClientNameFile(base)
	if base == "run.jsonl" {
		kept, copied := splitCopied(data)
		if copied > 0 {
			if w.noFileNames {
				data = kept
				w.events = append(w.events, fmt.Sprintf("%s: %d copied lines skipped: file names", name, copied))
			} else {
				names = true
			}
		}
	}
	w.add(name, data, names)
}

func isClientNameFile(base string) bool {
	switch base {
	case "copied.txt", "locked.txt", "diff.txt", "commands.jsonl",
		// A10: path lists the runner and the audit also write (exclude list, full check diffs, repair list).
		"exclude.txt", "full_diff.txt", "recheck_diff.txt", "repair.txt":
		return true
	}
	// A10: a step's .stdout (rclone lsf/check listings) and .stderr (errors naming files) hold names too.
	return strings.HasSuffix(base, ".rclone.jsonl") || strings.HasSuffix(base, ".stdout") || strings.HasSuffix(base, ".stderr")
}

// splitCopied drops the run.jsonl lines whose event is "copied" and reports how many it dropped.
func splitCopied(data []byte) ([]byte, int) {
	var kept []byte
	copied := 0
	for _, line := range bytes.SplitAfter(data, []byte("\n")) {
		var rec struct {
			Event string `json:"event"`
		}
		if len(bytes.TrimSpace(line)) > 0 && json.Unmarshal(line, &rec) == nil && rec.Event == "copied" {
			copied++
			continue
		}
		kept = append(kept, line...)
	}
	return kept, copied
}

// ---------------------------------------------------------------------------
// database and secrets access
// ---------------------------------------------------------------------------

func openDB(ctx context.Context, open func(context.Context) (*store.DB, error)) (*store.DB, error) {
	if open == nil {
		return nil, errNoDatastore
	}
	db, err := open(ctx)
	if err != nil {
		if db != nil {
			_ = db.Close()
		}
		return nil, err
	}
	if db == nil {
		return nil, errors.New("store returned no database")
	}
	return db, nil
}

func readSecrets(read func() (map[string]string, error)) (map[string]string, error) {
	if read == nil {
		return nil, errNoSecrets
	}
	return read()
}

// scrubValues returns the secret values to remove from every entry: each secret, the private_key and
// private_key_id inside gcs_key_json, and every secret-like setting value.
func scrubValues(secrets, settings map[string]string) []string {
	var out []string
	for name, v := range secrets {
		if v == "" {
			continue
		}
		out = append(out, v)
		if name == "gcs_key_json" {
			var k gcsKeyFile
			if json.Unmarshal([]byte(v), &k) == nil {
				out = append(out, k.PrivateKey, k.PrivateKeyID)
			}
		}
	}
	for k, v := range settings {
		if v != "" && isSecretKey(k) {
			out = append(out, v)
		}
	}
	return out
}

func isSecretKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return false
	}
	for _, w := range secretKeyWords {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

func stateOf(v string) string {
	if v == "" {
		return "not set"
	}
	return "set"
}

// ---------------------------------------------------------------------------
// scrubber (spec 24 s6 step 4)
// ---------------------------------------------------------------------------

// scrubber removes secret values in every form they can take in text: raw, JSON-escaped, newline-escaped,
// URL-query-escaped, and each line of a multi-line value. A PEM block is removed by a pattern that does not
// depend on the secret list.
type scrubber struct {
	needles [][]byte // longest first, so a whole value is removed before its parts
}

func newScrubber(values []string) *scrubber {
	seen := map[string]bool{}
	var list []string
	add := func(s string) {
		if len(s) >= supportMinNeedle && !seen[s] {
			seen[s] = true
			list = append(list, s)
		}
	}
	for _, v := range values {
		if v == "" {
			continue
		}
		add(v)
		add(strings.ReplaceAll(v, "\r\n", `\r\n`))
		add(strings.ReplaceAll(v, "\n", `\n`))
		add(url.QueryEscape(v))
		for _, j := range jsonForms(v) {
			add(j)
		}
		for _, line := range strings.Split(v, "\n") {
			add(strings.TrimSuffix(line, "\r"))
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return len(list[i]) > len(list[j]) })
	s := &scrubber{}
	for _, n := range list {
		s.needles = append(s.needles, []byte(n))
	}
	return s
}

// jsonForms returns v as it appears inside a JSON string, with and without HTML escaping.
func jsonForms(v string) []string {
	var out []string
	if b, err := json.Marshal(v); err == nil {
		out = append(out, string(b[1:len(b)-1]))
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err == nil {
		s := strings.TrimSuffix(buf.String(), "\n")
		out = append(out, s[1:len(s)-1])
	}
	return out
}

func (s *scrubber) apply(b []byte) []byte {
	b = pemBlockRe.ReplaceAll(b, redactedBytes)
	b = pemOpenRe.ReplaceAll(b, redactedBytes)
	for _, n := range s.needles {
		if bytes.Contains(b, n) {
			b = bytes.ReplaceAll(b, n, redactedBytes)
		}
	}
	return b
}

// ---------------------------------------------------------------------------
// history tables, trace, Event Log, small state files (F1)
// ---------------------------------------------------------------------------

// addHistory adds the tables that record what happened: every mail attempt, the incidents of the last 30 days, the
// settings history (secret-like values reduced, F21), who did what, and the skipped paths.
func addHistory(ctx context.Context, w *bundleWriter, db *store.DB, now time.Time) {
	if notes, err := db.ListNotifications(ctx, supportNotifRows); err != nil {
		w.note("database: notifications_recent.json is not available: " + err.Error())
	} else {
		if notes == nil {
			notes = []store.Notification{}
		}
		w.addJSON("notifications_recent.json", notes)
	}

	if incs, err := db.IncidentsSince(ctx, now.AddDate(0, 0, -supportIncidentDays)); err != nil {
		w.note("database: incidents_recent.json is not available: " + err.Error())
	} else {
		if incs == nil {
			incs = []store.Incident{}
		}
		names := false
		for i := range incs {
			names = names || incs[i].DetailJSON != ""
			if w.noFileNames && incs[i].DetailJSON != "" {
				incs[i].DetailJSON = ""
			}
		}
		w.addDetailJSON("incidents_recent.json", incs, names)
	}

	if chg, err := db.ListConfigChanges(ctx, supportChangeRows); err != nil {
		w.note("database: config_changes.json is not available: " + err.Error())
	} else {
		if chg == nil {
			chg = []store.ConfigChange{}
		}
		for i := range chg {
			chg[i].DiffJSON = reduceDiffJSON(chg[i].DiffJSON)
		}
		w.addJSON("config_changes.json", chg)
	}

	if aud, err := db.ListAudit(ctx, store.AuditFilter{Limit: supportAuditRows}); err != nil {
		w.note("database: audit_recent.json is not available: " + err.Error())
	} else {
		if aud == nil {
			aud = []store.AuditEvent{}
		}
		names := false
		for i := range aud {
			names = names || aud[i].Detail != ""
			if w.noFileNames && aud[i].Detail != "" {
				aud[i].Detail = ""
			}
		}
		w.addDetailJSON("audit_recent.json", aud, names)
	}

	if w.noFileNames {
		w.events = append(w.events, "skipped_paths.json: skipped: file names")
	} else if sp, err := db.AllSkippedPaths(ctx, 0); err != nil {
		w.note("database: skipped_paths.json is not available: " + err.Error())
	} else {
		if sp == nil {
			sp = []store.SkippedPath{}
		}
		js, _ := json.MarshalIndent(sp, "", "  ")
		w.add("skipped_paths.json", append(js, '\n'), len(sp) > 0)
	}
}

// reduceDiffJSON reduces the values of secret-like settings in a config_changes diff (the healthcheck URL and the
// proxy, F21), also in rows stored before the writer reduced them. An unreadable diff is replaced by a marker.
func reduceDiffJSON(raw string) string {
	var changes []store.Change
	if err := json.Unmarshal([]byte(raw), &changes); err != nil {
		return "<diff not readable: left out>"
	}
	for i := range changes {
		changes[i].OldValue = config.ReduceForLog(changes[i].Key, changes[i].OldValue)
		changes[i].NewValue = config.ReduceForLog(changes[i].Key, changes[i].NewValue)
	}
	b, err := json.Marshal(changes)
	if err != nil {
		return "<diff not readable: left out>"
	}
	return string(b)
}

// addPlainFile adds one small state file as it is (secrets are scrubbed by add). A missing file is noted.
func (w *bundleWriter) addPlainFile(name, path string) {
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		w.note(name + ": missing")
	case err != nil:
		w.note(name + ": unreadable: " + err.Error())
	default:
		w.add(name, data, false)
	}
}

func addEventLog(ctx context.Context, w *bundleWriter, fn func(context.Context, int) (string, error)) {
	if fn == nil {
		w.note("eventlog.txt: not included (no Event Log reader)")
		return
	}
	txt, err := guard(ctx, supportRcloneTimeout*2, func(c context.Context) (string, error) { return fn(c, supportEventLogRows) })
	if err != nil {
		w.note("eventlog.txt: not included: " + err.Error())
		return
	}
	w.add("eventlog.txt", []byte(txt), false)
}

// addTrace includes the flow trace files of the newest SupportBundleDays IST days, newest first, each cut to its
// last SupportBundleTraceTail bytes. The trace holds counts and verdicts; its facts also hold source folder paths
// (read_path), so with NoFileNames every path-like field is redacted and a line that is not whole JSON is dropped.
func (w *bundleWriter) addTrace(now time.Time, dir string) {
	var xf func([]byte) []byte
	if w.noFileNames {
		xf = redactTracePaths
	}
	w.addDatedFiles(now, dir, "trace/", traceNameRe, SupportBundleTraceTail, xf)
}

// redactTracePaths keeps each whole JSON line of a trace tail and replaces every string value whose key holds
// "path" (at any depth) with "<redacted>". A line that does not parse (the cut first line) is dropped.
func redactTracePaths(data []byte) []byte {
	var out bytes.Buffer
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var v any
		if json.Unmarshal(line, &v) != nil {
			continue
		}
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		if enc.Encode(redactPathFields(v)) != nil {
			continue
		}
	}
	return out.Bytes()
}

func redactPathFields(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if strings.Contains(strings.ToLower(k), "path") {
				t[k] = redactAll(x)
			} else {
				t[k] = redactPathFields(x)
			}
		}
		return t
	case []any:
		for i := range t {
			t[i] = redactPathFields(t[i])
		}
	}
	return v
}

// redactAll replaces every string below x; numbers and booleans stay.
func redactAll(x any) any {
	switch t := x.(type) {
	case string:
		return "<redacted>"
	case []any:
		for i := range t {
			t[i] = redactAll(t[i])
		}
		return t
	case map[string]any:
		for k := range t {
			t[k] = redactAll(t[k])
		}
		return t
	}
	return x
}

func (w *bundleWriter) addDatedFiles(now time.Time, dir, prefix string, re *regexp.Regexp, tail int64, xf func([]byte) []byte) {
	listing, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			w.note(prefix + ": folder missing")
		} else {
			w.note(prefix + ": " + err.Error())
		}
		return
	}
	today := now.In(buildinfo.IST())
	days := map[string]bool{}
	for back := 0; back < SupportBundleDays; back++ {
		days[today.AddDate(0, 0, -back).Format("2006-01-02")] = true
	}
	var names []string
	for _, de := range listing {
		if de.IsDir() {
			continue
		}
		if m := re.FindStringSubmatch(de.Name()); m != nil && days[m[1]] {
			names = append(names, de.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, n := range names {
		entry := prefix + n
		data, size, rErr := readTail(filepath.Join(dir, n), tail)
		if rErr != nil {
			w.note(entry + ": unreadable: " + rErr.Error())
			continue
		}
		if size == 0 {
			continue
		}
		if xf != nil {
			data = xf(data)
			if len(data) == 0 {
				continue
			}
		}
		if size > tail {
			data = append([]byte(fmt.Sprintf("...truncated, original size %d bytes\n", size)), data...)
			w.events = append(w.events, fmt.Sprintf("%s: truncated, original size %d bytes", entry, size))
		}
		w.add(entry, data, false)
	}
}
