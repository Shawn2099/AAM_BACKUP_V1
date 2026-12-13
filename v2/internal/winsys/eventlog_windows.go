//go:build windows

package winsys

import (
	"context"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc/eventlog"
)

// RegisterEventSource registers the AamBackup Event Log source.
func RegisterEventSource(source string) error {
	if ok, err := EventSourceRegistered(source); err == nil && ok {
		return nil
	}
	return eventlog.InstallAsEventCreate(source, eventlog.Error|eventlog.Warning|eventlog.Info)
}

// RemoveEventSource unregisters the Event Log source.
func RemoveEventSource(source string) error {
	return eventlog.Remove(source)
}

// EventLog writes one entry to the Windows Application Event Log.
func EventLog(id int, typ, msg string) error {
	if id < 1 || id > 1000 {
		return fmt.Errorf("winsys: event log id %d out of range 1..1000", id)
	}
	el, err := eventlog.Open(EventSource)
	if err != nil {
		return err
	}
	defer func() { _ = el.Close() }()

	switch typ {
	case "INFO", "Information":
		return el.Info(uint32(id), msg)
	case "WARN", "Warning":
		return el.Warning(uint32(id), msg)
	default:
		return el.Error(uint32(id), msg)
	}
}

// EventLogAdapter implements notify.EventLogWriter using winsys.EventLog.
type EventLogAdapter struct{}

// Info writes an Information Event Log entry.
func (EventLogAdapter) Info(id int, msg string) error { return EventLog(id, "INFO", msg) }

// Warning writes a Warning Event Log entry.
func (EventLogAdapter) Warning(id int, msg string) error { return EventLog(id, "WARN", msg) }

// Error writes an Error Event Log entry.
func (EventLogAdapter) Error(id int, msg string) error { return EventLog(id, "ERROR", msg) }

// ReadEventLog returns the newest max Application Event Log entries of the AAM source (newest first) as text,
// for the support bundle. It only reads: wevtutil qe. An error names why the entries could not be read.
func ReadEventLog(ctx context.Context, max int) (string, error) {
	if max <= 0 {
		max = 200
	}
	q := fmt.Sprintf("*[System[Provider[@Name='%s']]]", EventSource)
	res := RunSystemTool(ctx, "wevtutil", []string{"qe", "Application", "/q:" + q, fmt.Sprintf("/c:%d", max), "/rd:true", "/f:text"}, 45*time.Second)
	if res.SpawnErr != nil {
		return "", res.SpawnErr
	}
	if res.TimedOut {
		return "", fmt.Errorf("wevtutil: no answer in time")
	}
	if res.Exit != 0 {
		return "", fmt.Errorf("wevtutil exit %d: %s", res.Exit, strings.TrimSpace(res.Stderr))
	}
	return res.Stdout, nil
}
