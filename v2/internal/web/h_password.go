package web

// POST /settings/password (17 s6.11). Changes or clears the admin or the viewer password. Every password
// change changes the fingerprint (03 s10.9), so every session is ended: the cookie is cleared and the
// answer is 303 to the login page. No password or hash is logged or echoed.

import (
	"crypto/rand"
	"io"
	"net/http"

	"aam/internal/config"
	"aam/internal/password"
	"aam/internal/store"
)

// passwordKeys maps the which field to its settings key and the key of the other role. An unknown which
// gives empty keys.
func passwordKeys(which string) (key, other string) {
	switch which {
	case "admin":
		return store.KeyAdminHash, store.KeyViewerHash
	case "viewer":
		return store.KeyViewerHash, store.KeyAdminHash
	}
	return "", ""
}

// settingsPasswordHandler is POST /settings/password (17 s6.11).
func settingsPasswordHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		if cfg == nil || d.Store == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		var rnd io.Reader = rand.Reader
		if d.Rand != nil {
			rnd = d.Rand
		}
		if err := r.ParseForm(); err != nil {
			writeMessage(w, message{
				Code:     http.StatusBadRequest,
				Title:    "AAM Backup could not read the form",
				Lines:    []string{"Reload the settings page. Then try again."},
				LinkHref: "/settings",
				LinkText: "Back to settings",
			})
			return
		}

		// Step 1: which and clear.
		which := r.PostForm.Get("which")
		key, other := passwordKeys(which)
		if key == "" {
			writeMessage(w, message{
				Code:     http.StatusBadRequest,
				Title:    "This password name is not known",
				Lines:    []string{"Choose the admin password or the viewer password."},
				LinkHref: "/settings",
				LinkText: "Back to settings",
			})
			return
		}
		ctx := r.Context()
		clearReq := r.PostForm.Get("clear") == "true"
		if clearReq && which == "admin" {
			writeMessage(w, message{
				Code:     http.StatusBadRequest,
				Title:    "The admin password cannot be cleared",
				Lines:    []string{"Only the viewer password can be cleared."},
				LinkHref: "/settings",
				LinkText: "Back to settings",
			})
			return
		}

		// Step 2: clearing the viewer password stores an empty hash.
		if clearReq {
			if err := d.Store.SetSetting(ctx, key, ""); err != nil {
				log.Error("password_save_failed", "which", which, "actor", settingsActor, "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
			log.Info("password_set", "which", which, "actor", settingsActor)
			signOutAfterPasswordChange(w)
			return
		}

		// Step 3: the new password must match, pass CheckNew and differ from the other role's password.
		newPW := r.PostForm.Get("new")
		if newPW != r.PostForm.Get("confirm") {
			refusePassword(w, d, cfg, "The two passwords are not the same.")
			return
		}
		if err := password.CheckNew(newPW); err != nil {
			refusePassword(w, d, cfg, err.Error())
			return
		}
		otherHash, _, err := d.Store.GetSetting(ctx, other)
		if err != nil {
			log.Error("password_save_failed", "which", which, "actor", settingsActor, "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		if otherHash != "" {
			same, err := password.Verify(otherHash, newPW)
			if err != nil {
				log.Error("password_save_failed", "which", which, "actor", settingsActor, "err", err.Error())
				writeMessage(w, programErrorMessage())
				return
			}
			if same {
				refusePassword(w, d, cfg, "The admin password and the viewer password must be different.")
				return
			}
		}
		h, err := password.Hash(newPW, rnd)
		if err != nil {
			log.Error("password_save_failed", "which", which, "actor", settingsActor, "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		if err := d.Store.SetSetting(ctx, key, h); err != nil {
			log.Error("password_save_failed", "which", which, "actor", settingsActor, "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}

		// Step 4.
		log.Info("password_set", "which", which, "actor", settingsActor)
		signOutAfterPasswordChange(w)
	})
}

// signOutAfterPasswordChange clears the session cookie and answers 303 to the login page with the done
// marker of 17 s6.11 step 4.
func signOutAfterPasswordChange(w http.ResponseWriter) {
	clearSessionCookie(w)
	redirect(w, "/login?done=password_changed", http.StatusSeeOther)
}

// refusePassword re-renders the settings page with 422 and the reason. The passwords are never echoed.
func refusePassword(w http.ResponseWriter, d ServerDeps, cfg *config.Config, reason string) {
	renderSettings(w, d, http.StatusUnprocessableEntity, cfg, settingsView{
		vals:   settingsValues(cfg),
		errors: []string{reason},
	})
}
