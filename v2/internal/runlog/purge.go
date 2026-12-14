package runlog

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/winsys"
)

var (
	reDayDir  = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})$`)
	reLogFile = regexp.MustCompile(`^(?:(?:aam|watchdog)-)?(\d{4}-\d{2}-\d{2})\.jsonl$|^crash-(\d{4}-\d{2}-\d{2})-\d{6}-\d+\.txt$`)
)

// PurgeOlderThan removes dated run_logs folders or dated aam/watchdog log files and bare dated flow-trace files (YYYY-MM-DD.jsonl) older than age.
// Age must be a positive whole number of days (24h multiples). Missing dir returns nil, nil.
func PurgeOlderThan(dir string, age time.Duration, now time.Time) ([]string, error) {
	if age <= 0 || age%(24*time.Hour) != 0 {
		return nil, fmt.Errorf("runlog: age must be a positive whole number of days, got %v", age)
	}
	limitDays := int(age / (24 * time.Hour))

	ist := buildinfo.IST()
	nowIST := now.In(ist)
	today := time.Date(nowIST.Year(), nowIST.Month(), nowIST.Day(), 0, 0, 0, 0, ist)

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer func() { _ = root.Close() }()

	var (
		removed  []string
		firstErr error
	)

	for _, ent := range entries {
		name := ent.Name()
		var dateStr string
		var isDir, isCrash bool

		if ent.IsDir() {
			m := reDayDir.FindStringSubmatch(name)
			if m == nil {
				continue
			}
			dateStr = m[1]
			isDir = true
		} else if ent.Type().IsRegular() {
			m := reLogFile.FindStringSubmatch(name)
			if m == nil {
				continue
			}
			dateStr = m[1]
			if dateStr == "" {
				dateStr = m[2]
				isCrash = true
			}
			isDir = false
		} else {
			continue
		}

		d, err := time.ParseInLocation("2006-01-02", dateStr, ist)
		if err != nil {
			continue
		}
		if !d.AddDate(0, 0, limitDays).Before(today) {
			continue
		}

		if isDir {
			err = root.RemoveAll(name)
		} else {
			err = root.Remove(name)
		}
		if err != nil {
			// A running service keeps its own crash file open for its whole life (applog.OpenCrashFile), so after
			// an uptime longer than age that file cannot be removed (sharing violation only; other errors still count). That is not a purge failure: the file goes at
			// a later purge, after the service has stopped.
			if firstErr == nil && !errors.Is(err, os.ErrNotExist) && !skipCrashErr(isCrash, err) {
				firstErr = err
			}
			continue
		}
		removed = append(removed, name)
	}

	return removed, firstErr
}

// skipCrashErr reports whether a failed removal is the one case that is not a purge failure: a crash file
// that another handle (the running service) holds open.
func skipCrashErr(isCrash bool, err error) bool {
	return isCrash && winsys.IsFileInUse(err)
}
