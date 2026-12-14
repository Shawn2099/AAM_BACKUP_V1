package web

// The colour theme choice (W3, A7). The person picks Same As This Computer, Light or Dark on the Account page.
// The choice is one cookie. The server writes it as data-theme on the html element of every page. No script and
// no database change. "Same as this computer" is no cookie and no attribute: the stylesheet follows the system.

import (
	"bytes"
	"net/http"
)

const themeCookieName = "aam_theme"

// themeMaxAge is one year, in seconds.
const themeMaxAge = 365 * 24 * 60 * 60

// themeWriter carries the theme of the request cookie to writeHTMLPage.
type themeWriter struct {
	http.ResponseWriter
	theme string // "light" or "dark"
}

// Unwrap lets http.ResponseController reach the real writer.
func (w *themeWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// themeFromCookie returns "light" or "dark" for a valid cookie and "" for anything else.
func themeFromCookie(r *http.Request) string {
	c, err := r.Cookie(themeCookieName)
	if err != nil {
		return ""
	}
	if c.Value == "light" || c.Value == "dark" {
		return c.Value
	}
	return ""
}

// withTheme wraps w when the request has a theme cookie.
func withTheme(w http.ResponseWriter, r *http.Request) http.ResponseWriter {
	if t := themeFromCookie(r); t != "" {
		return &themeWriter{ResponseWriter: w, theme: t}
	}
	return w
}

// themeOf finds the theme in the chain of wrapped writers.
func themeOf(w http.ResponseWriter) string {
	for w != nil {
		if tw, ok := w.(*themeWriter); ok {
			return tw.theme
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return ""
		}
		w = u.Unwrap()
	}
	return ""
}

// applyTheme sets data-theme on the html element of a rendered page.
func applyTheme(body []byte, theme string) []byte {
	if theme == "" {
		return body
	}
	return bytes.Replace(body, []byte(`<html lang="en">`), []byte(`<html lang="en" data-theme="`+theme+`">`), 1)
}

// writeThemeCookie stores the choice. "system" (or anything else) removes the cookie.
func writeThemeCookie(w http.ResponseWriter, choice string) {
	c := &http.Cookie{Name: themeCookieName, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
	if choice == "light" || choice == "dark" {
		c.Value = choice
		c.MaxAge = themeMaxAge
	} else {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// themePostHandler is POST /account/theme.
func themePostHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			redirect(w, "/account", http.StatusSeeOther)
			return
		}
		writeThemeCookie(w, r.PostForm.Get("theme"))
		redirect(w, "/account?done=theme", http.StatusSeeOther)
	})
}
