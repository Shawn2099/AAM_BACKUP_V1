package web

// The Users page (P281, Stitch u1), for the Admin with a fresh password login: list, Add User (always a User),
// Rename, Reset Password and Remove User. A new or reset password must be changed at the next login. Each form
// has a token that works once, and at most userChangesPerHour changes are done in an hour.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"aam/internal/password"
	"aam/internal/store"
)

const (
	userChangesPerHour = 30
	formTokensKept     = 500

	msgAlreadyDone = "This was already done."
	msgFormOld     = "This form is too old. Reload the page. Then try again."
	msgTooMany     = "AAM Backup does at most 30 user changes in one hour. Try again later."
	msgNameTaken   = "A user with this name exists."
	msgMismatch    = "The two passwords are not the same."
)

type formToken struct {
	user int64 // the Admin the form was made for
	used bool
}

// userForms holds the single-use form tokens and the times of the user changes. Both are in memory: a restart
// makes every open form too old.
type userForms struct {
	mu      sync.Mutex
	tokens  map[string]*formToken
	order   []string
	changes []time.Time
}

func (f *userForms) issue(d ServerDeps, user int64) (string, error) {
	var rnd io.Reader = rand.Reader
	if d.Rand != nil {
		rnd = d.Rand
	}
	var b [16]byte
	if _, err := io.ReadFull(rnd, b[:]); err != nil {
		return "", err
	}
	t := hex.EncodeToString(b[:])
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tokens == nil {
		f.tokens = map[string]*formToken{}
	}
	f.tokens[t] = &formToken{user: user}
	f.order = append(f.order, t)
	for len(f.order) > formTokensKept {
		delete(f.tokens, f.order[0])
		f.order = f.order[1:]
	}
	return t, nil
}

// take uses the token of one change. It answers "" when the change may be done now.
func (f *userForms) take(token string, user int64, now time.Time) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.tokens[token]
	switch {
	case t == nil || t.user != user:
		return msgFormOld
	case t.used:
		return msgAlreadyDone
	}
	f.changes = slices.DeleteFunc(f.changes, func(at time.Time) bool { return now.Sub(at) >= time.Hour })
	if len(f.changes) >= userChangesPerHour {
		return msgTooMany
	}
	t.used = true
	f.changes = append(f.changes, now)
	return ""
}

type userRow struct {
	ID        int64
	Name      string
	Role      string
	LastLogin string
	Note      string
	Admin     bool
}

type usersPage struct {
	Field string
	layoutData
	Rows   []userRow
	Token  string
	Notice string
	Error  string
	Name   string // the name typed into Add User, kept after a refusal
}

// userActionPage is the page of one change of one user: a form or a confirm question.
type userActionPage struct {
	Field string
	Typed string // the name in the rename box: what the Admin typed, else the name now
	layoutData
	ID      int64
	Action  string // rename, reset or remove
	Heading string
	Target  string
	Button  string
	Token   string
	Error   string
}

// userNotice is the done line of /users. It names the person when the redirect carries the name.
func userNotice(done, name string) string {
	if len([]rune(name)) > 40 {
		name = ""
	}
	if name == "" {
		return map[string]string{
			"added":   "AAM Backup added the user. The user must change the password at the first login.",
			"renamed": "AAM Backup changed the name.",
			"reset":   "AAM Backup set the new password. The user must change it at the next login.",
			"removed": "AAM Backup removed the user.",
		}[done]
	}
	switch done {
	case "added":
		return "AAM Backup added " + name + ". " + name + " must change the password at the first login."
	case "renamed":
		return "AAM Backup changed the name to " + name + "."
	case "reset":
		return "AAM Backup set the new password for " + name + ". " + name + " must change it at the next login."
	case "removed":
		return "AAM Backup removed " + name + "."
	}
	return ""
}

func usersDoneHref(done, name string) string {
	return "/users?done=" + done + "&name=" + url.QueryEscape(name)
}

var userActions = map[string]struct{ heading, button string }{
	"rename": {"Rename User", "Save Name"},
	"reset":  {"Reset Password", "Reset Password"},
	"remove": {"Remove User", "Remove User"},
}

type usersHandlers struct {
	d     ServerDeps
	forms userForms
}

func (h *usersHandlers) render(w http.ResponseWriter, r *http.Request, status int, notice, errText, name string) {
	log := logOf(h.d)
	c, ok := claimsOf(r.Context())
	if !ok || h.d.Store == nil {
		writeMessage(w, programErrorMessage())
		return
	}
	list, err := h.d.Store.ListUsers(r.Context(), false)
	if err != nil {
		log.Error("users_page", "err", err.Error())
		writeMessage(w, programErrorMessage())
		return
	}
	token, err := h.forms.issue(h.d, c.UserID)
	if err != nil {
		log.Error("users_page", "err", err.Error())
		writeMessage(w, programErrorMessage())
		return
	}
	page := usersPage{layoutData: layoutFor(r.Context(), "Users"), Token: token, Notice: notice, Error: errText, Name: name, Field: fieldOf(errText, "password")}
	for _, u := range list {
		row := userRow{ID: u.ID, Name: u.Name, Role: "User", LastLogin: "Never", Admin: u.Role == store.RoleAdmin}
		if row.Admin {
			row.Role = "Admin"
		}
		if u.LastLoginAt != nil {
			row.LastLogin = formatIST(*u.LastLoginAt)
		}
		if u.MustChange {
			row.Note = "Must change the password"
		}
		page.Rows = append(page.Rows, row)
	}
	slices.SortStableFunc(page.Rows, func(a, b userRow) int {
		switch {
		case a.Admin == b.Admin:
			return 0
		case a.Admin:
			return -1
		}
		return 1
	})
	body, err := renderPage("users", page)
	if err != nil {
		log.Error("render", "page", "users", "err", err.Error())
		writeMessage(w, programErrorMessage())
		return
	}
	writeHTMLPage(w, status, body)
}

// knownName returns the name query value only when a user of that name exists (removed users included, for
// "removed"). Any other text is never shown on the page.
func (h *usersHandlers) knownName(r *http.Request) string {
	name := r.URL.Query().Get("name")
	if name == "" || h.d.Store == nil {
		return ""
	}
	list, err := h.d.Store.ListUsers(r.Context(), true)
	if err != nil {
		return ""
	}
	for _, u := range list {
		if u.Name == name {
			return name
		}
	}
	return ""
}

func (h *usersHandlers) page() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.render(w, r, http.StatusOK, userNotice(r.URL.Query().Get("done"), h.knownName(r)), "", "")
	})
}

func writeUsersRefused(w http.ResponseWriter, line string) {
	writeMessage(w, message{Code: http.StatusConflict, Title: "AAM Backup did not change the users",
		Lines: []string{line}, LinkHref: "/users", LinkText: "Back To Users"})
}

// newPasswordHash checks a password the Admin typed for name and hashes it. reason is a plain refusal.
func (h *usersHandlers) newPasswordHash(r *http.Request, name string) (hash, reason string, err error) {
	pw := r.PostForm.Get("password")
	if pw != r.PostForm.Get("confirm") {
		return "", msgMismatch, nil
	}
	if err := password.CheckNew(pw); err != nil {
		return "", passwordWords(err), nil
	}
	if err := password.CheckNotName(pw, name); err != nil {
		return "", passwordWords(err), nil
	}
	var rnd io.Reader = rand.Reader
	if h.d.Rand != nil {
		rnd = h.d.Rand
	}
	hash, err = password.Hash(pw, rnd)
	return hash, "", err
}

func (h *usersHandlers) add() http.Handler {
	log := logOf(h.d)
	now := clockOf(h.d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := claimsOf(r.Context())
		if !ok || h.d.Store == nil || r.ParseForm() != nil {
			writeMessage(w, programErrorMessage())
			return
		}
		typed := r.PostForm.Get("name")
		name, err := password.CheckUserName(typed)
		if err != nil {
			h.render(w, r, http.StatusUnprocessableEntity, "", passwordWords(err), typed)
			return
		}
		hash, reason, err := h.newPasswordHash(r, name)
		if err != nil {
			log.Error("user_add", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		if reason != "" {
			h.render(w, r, http.StatusUnprocessableEntity, "", reason, typed)
			return
		}
		if line := h.forms.take(r.PostForm.Get("token"), c.UserID, now()); line != "" {
			writeUsersRefused(w, line)
			return
		}
		_, err = h.d.Store.CreateUser(r.Context(), store.NewUser{Name: name, Role: store.RoleUser, Hash: hash, MustChange: true}, actorOf(r))
		switch {
		case errors.Is(err, store.ErrNameTaken):
			h.render(w, r, http.StatusUnprocessableEntity, "", msgNameTaken, typed)
		case err != nil:
			log.Error("user_add", "err", err.Error())
			writeMessage(w, programErrorMessage())
		default:
			log.Info("user_added", "user", name, "actor", actorString(r))
			redirect(w, usersDoneHref("added", name), http.StatusSeeOther)
		}
	})
}

// target is the active user of the path, and whether the action is allowed for that user. The Admin can only be
// renamed: the Admin changes the own password on the Account page, and cannot be removed.
func (h *usersHandlers) target(w http.ResponseWriter, r *http.Request) (store.User, string, bool) {
	action := r.PathValue("action")
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if _, known := userActions[action]; !known || err != nil || h.d.Store == nil {
		writeNoUser(w)
		return store.User{}, "", false
	}
	u, err := h.d.Store.UserByID(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrNotFound) || (err == nil && u.RemovedAt != nil) ||
		(err == nil && u.Role == store.RoleAdmin && action != "rename"):
		writeNoUser(w)
		return store.User{}, "", false
	case err != nil:
		logOf(h.d).Error("user_change", "err", err.Error())
		writeMessage(w, programErrorMessage())
		return store.User{}, "", false
	}
	return u, action, true
}

func writeNoUser(w http.ResponseWriter) {
	writeMessage(w, message{Code: http.StatusNotFound, Title: "Page Not Found",
		Lines: []string{"There is no such user, or this change is not possible."}, LinkHref: "/users", LinkText: "Back To Users"})
}

func (h *usersHandlers) renderAction(w http.ResponseWriter, r *http.Request, status int, u store.User, action, errText string) {
	c, _ := claimsOf(r.Context())
	token, err := h.forms.issue(h.d, c.UserID)
	if err != nil {
		writeMessage(w, programErrorMessage())
		return
	}
	a := userActions[action]
	body, err := renderPage("useraction", userActionPage{layoutData: layoutFor(r.Context(), "Users"), ID: u.ID, Action: action,
		Heading: a.heading, Button: a.button, Target: u.Name, Token: token, Error: errText, Field: fieldOf(errText, "password"), Typed: typedName(r, u.Name)})
	if err != nil {
		logOf(h.d).Error("render", "page", "useraction", "err", err.Error())
		writeMessage(w, programErrorMessage())
		return
	}
	writeHTMLPage(w, status, body)
}

func (h *usersHandlers) actionPage() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, action, ok := h.target(w, r); ok {
			h.renderAction(w, r, http.StatusOK, u, action, "")
		}
	})
}

func (h *usersHandlers) actionPost() http.Handler {
	log := logOf(h.d)
	now := clockOf(h.d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := claimsOf(r.Context())
		if !ok || r.ParseForm() != nil {
			writeMessage(w, programErrorMessage())
			return
		}
		// A second submit of a removal finds no user: the used token answers first.
		token := r.PostForm.Get("token")
		if h.forms.used(token, c.UserID) {
			writeUsersRefused(w, msgAlreadyDone)
			return
		}
		u, action, ok := h.target(w, r)
		if !ok {
			return
		}
		var name, hash, reason string
		var err error
		switch action {
		case "rename":
			if name, err = password.CheckUserName(r.PostForm.Get("name")); err != nil {
				reason, err = passwordWords(err), nil
			}
		case "reset":
			hash, reason, err = h.newPasswordHash(r, u.Name)
		}
		if err != nil {
			log.Error("user_change", "action", action, "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		if reason != "" {
			h.renderAction(w, r, http.StatusUnprocessableEntity, u, action, reason)
			return
		}
		if line := h.forms.take(token, c.UserID, now()); line != "" {
			writeUsersRefused(w, line)
			return
		}
		done, shown := "", u.Name
		switch action {
		case "rename":
			shown = name
			done, err = "renamed", h.d.Store.RenameUser(r.Context(), u.ID, name, actorOf(r))
		case "reset":
			done, err = "reset", h.d.Store.SetUserPassword(r.Context(), u.ID, hash, true, actorOf(r))
		case "remove":
			done, err = "removed", h.d.Store.RemoveUser(r.Context(), u.ID, actorOf(r))
		}
		switch {
		case errors.Is(err, store.ErrNameTaken):
			h.renderAction(w, r, http.StatusUnprocessableEntity, u, action, msgNameTaken)
		case errors.Is(err, store.ErrNotFound):
			writeNoUser(w)
		case err != nil:
			log.Error("user_change", "action", action, "err", err.Error())
			writeMessage(w, programErrorMessage())
		default:
			log.Info("user_changed", "action", action, "user", shown, "actor", actorString(r))
			redirect(w, usersDoneHref(done, shown), http.StatusSeeOther)
		}
	})
}

// used reports whether the token of this Admin has done its change.
func (f *userForms) used(token string, user int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.tokens[token]
	return t != nil && t.user == user && t.used
}

func typedName(r *http.Request, now string) string {
	if v := r.PostFormValue("name"); v != "" {
		return v
	}
	return now
}
