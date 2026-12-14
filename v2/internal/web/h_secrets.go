package web

// POST /settings/secret (17 s6.11). One secret per request: the Gmail app password (urlencoded or
// multipart value), the NAS password (value, not trimmed) or the Google service-account key (multipart
// file). The secret value is never logged, never echoed and never kept after the request.

import (
	"io"
	"net/http"
	"strings"

	"aam/internal/password"
	"aam/internal/secrets"
)

// secretOutcome is the result of one secret save: the notice on success, the warnings of the store, or
// the refusal text when the value does not pass the web rules (422).
type secretOutcome struct {
	notice   string
	warnings []string
	refused  string
}

// settingsSecretHandler is POST /settings/secret (17 s6.11). Success answers 200 with the settings page
// and the notice of the secret; a refused value answers 422; an unknown name answers 400; a save failure
// answers 500 and changes nothing.
func settingsSecretHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := configOf(d)
		if cfg == nil || d.Secrets == nil {
			writeMessage(w, programErrorMessage())
			return
		}
		if err := parseSecretForm(r); err != nil {
			writeMessage(w, message{
				Code:     http.StatusBadRequest,
				Title:    "AAM Backup could not read the form",
				Lines:    []string{"Reload the settings page. Then try again."},
				LinkHref: "/settings",
				LinkText: "Back To Settings",
			})
			return
		}

		name := r.PostFormValue("name")
		var (
			out secretOutcome
			err error
		)
		switch name {
		case secrets.NameSMTPPassword:
			out, err = saveSMTPSecret(d, r.PostFormValue("value"))
		case secrets.NameNASPassword:
			out, err = saveNASSecret(d, r.PostFormValue("value"))
		case secrets.NameGCSKeyJSON:
			out, err = saveGCSSecret(d, r)
		default:
			writeMessage(w, message{
				Code:     http.StatusBadRequest,
				Title:    "AAM Backup cannot set this item here",
				Lines:    []string{"This page sets only the Gmail app password, the NAS password and the Google Cloud key."},
				LinkHref: "/settings",
				LinkText: "Back To Settings",
			})
			return
		}
		if err != nil {
			// The error text of the store names no value; the secret itself is not logged.
			log.Error("secret_save_failed", "name", name, "actor", actorString(r), "err", err.Error())
			writeMessage(w, message{
				Code:  http.StatusInternalServerError,
				Title: "AAM Backup could not save the password",
				Lines: []string{"AAM Backup did not change the file with the passwords. Try again. If it fails again, run aam doctor on the main server."},
			})
			return
		}
		if out.refused != "" {
			renderSettings(w, d, http.StatusUnprocessableEntity, cfg, settingsView{
				vals:   settingsValues(cfg),
				errors: []string{out.refused},
			})
			return
		}
		log.Info("secret_set", "name", name, "actor", actorString(r))
		audit(r.Context(), d.Store, log, actorOf(r), auditSecret, name, nil)
		if d.SecretSaved != nil {
			d.SecretSaved()
		}
		renderSettings(w, d, http.StatusOK, cfg, settingsView{
			vals:     settingsValues(cfg),
			notice:   out.notice,
			warnings: secretLooks(out.warnings),
		})
	})
}

// parseSecretForm reads a multipart form when the request is multipart, and a urlencoded form otherwise.
// The body is already capped by limitBody (17 s6.3 step 3).
func parseSecretForm(r *http.Request) error {
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return r.ParseMultipartForm(HTTPMaxBodyBytes)
	}
	return r.ParseForm()
}

// saveSMTPSecret stores the Gmail app password. The spaces are removed (03 s10.5), then the value must be
// non-empty, at most PasswordMaxLength bytes and free of control characters.
func saveSMTPSecret(d ServerDeps, raw string) (secretOutcome, error) {
	norm, _, err := secrets.NormalizeSMTPPassword(raw)
	if err != nil {
		return secretOutcome{refused: "The Gmail app password is empty. Type the 16-letter app password. AAM Backup removes the spaces."}, nil
	}
	if len(norm) > password.PasswordMaxLength || hasControl(norm) {
		return secretOutcome{refused: "The Gmail app password has characters that AAM Backup cannot use. Type it again."}, nil
	}
	warns, err := d.Secrets.Set(secrets.NameSMTPPassword, []byte(raw))
	if err != nil {
		return secretOutcome{}, err
	}
	out := secretOutcome{notice: "AAM Backup saved the password. The next email uses it. The email warning goes away after AAM Backup sends an email."}
	for _, w := range warns {
		out.warnings = append(out.warnings, w.Msg)
	}
	return out, nil
}

// saveNASSecret stores the NAS password exactly as typed: 1 to 256 characters, no control characters.
func saveNASSecret(d ServerDeps, raw string) (secretOutcome, error) {
	if err := secrets.ValidateNASPassword(raw); err != nil {
		if raw == "" {
			return secretOutcome{refused: "Type the NAS password."}, nil
		}
		return secretOutcome{refused: "AAM Backup cannot use this NAS password. Type it again."}, nil
	}
	if len(raw) > password.PasswordMaxLength {
		return secretOutcome{refused: "The NAS password is too long."}, nil
	}
	if hasControl(raw) {
		return secretOutcome{refused: "The NAS password cannot contain tabs, line breaks or other control characters."}, nil
	}
	if _, err := d.Secrets.Set(secrets.NameNASPassword, []byte(raw)); err != nil {
		return secretOutcome{}, err
	}
	return secretOutcome{notice: "AAM Backup saved the password. The next backup to the NAS uses it."}, nil
}

// saveGCSSecret stores the service-account key from the multipart file "file" after secrets.ValidateGCSKey.
// The key text is never shown; the notice names only the client_email.
func saveGCSSecret(d ServerDeps, r *http.Request) (secretOutcome, error) {
	f, _, err := r.FormFile("file")
	if err != nil {
		return secretOutcome{refused: "Choose the Google Cloud key file (a .json file)."}, nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, HTTPMaxBodyBytes))
	if err != nil {
		return secretOutcome{refused: "AAM Backup could not read the key file. Choose it again."}, nil
	}
	email, err := secrets.ValidateGCSKey(data)
	if err != nil {
		return secretOutcome{refused: "This file is not a Google Cloud key file. Choose the .json key file that support gave you."}, nil
	}
	if _, err := d.Secrets.Set(secrets.NameGCSKeyJSON, data); err != nil {
		return secretOutcome{}, err
	}
	return secretOutcome{notice: "AAM Backup saved the key for " + email + "."}, nil
}

// secretLooks puts the warnings of a secret save into the list at the top of the settings page.
func secretLooks(warnings []string) []settingsLook {
	var out []settingsLook
	for _, w := range warnings {
		out = append(out, settingsLook{Text: fullStop(w)})
	}
	return out
}
