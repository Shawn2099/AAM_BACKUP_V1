package web

// "Close" on an item of "Needs Your Action". Closing hides the item only: nothing is approved and no problem
// is solved. The item comes back when the next backup of its destination ran and the problem is still there,
// and after closeHides at the latest, so nothing stays hidden while no backup runs.

import (
	"net/http"
	"time"

	"aam/internal/store"
)

// closeHides is the longest time a closed item stays hidden.
const closeHides = 24 * time.Hour

const closedPrefix = "ui_closed:"

// closedHidden reports whether the item with key, about target ("" for both), is still hidden.
func closedHidden(settings map[string]string, runs []store.Run, key, target string, now time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, settings[closedPrefix+key])
	if err != nil || now.Sub(at) >= closeHides {
		return false
	}
	for _, r := range runs {
		// A running backup has not checked yet, and a missed one checks nothing.
		if r.Job == "backup" && (target == "" || r.Target == target) && r.Status != "RUNNING" &&
			r.Status != "MISSED" && r.EnqueuedAt.After(at) {
			return false
		}
	}
	return true
}

// closeHandler is POST /actions/close (form field key). A key that is not on the dashboard does nothing.
func closeHandler(d ServerDeps) http.Handler {
	now := clockOf(d)
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		if d.Store == nil || cfg == nil || r.ParseForm() != nil {
			writeMessage(w, programErrorMessage())
			return
		}
		ctx := r.Context()
		clock := now()
		page, err := statusPageFor(ctx, d, cfg, clock, log, roleOf(ctx), "")
		if err != nil {
			log.Error("close", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		key := r.PostForm.Get("key")
		for _, it := range page.Actions {
			title, target, ok := it.Title, "", false
			switch {
			case it.Prompt != nil && it.Prompt.Key == key:
				target, ok = it.Prompt.Target, true
			case it.Problem != nil && it.Problem.Key == key:
				target, ok = it.Problem.Target, true
			}
			if !ok {
				continue
			}
			if err := d.Store.SetSetting(ctx, closedPrefix+key, clock.UTC().Format(time.RFC3339Nano)); err != nil {
				log.Error("close", "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
			audit(ctx, d.Store, log, actorOf(r), auditClose, target, map[string]any{"title": title})
			break
		}
		redirect(w, "/status", http.StatusSeeOther)
	})
}
