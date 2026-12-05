package web

// Embedded templates and the shared page layout (17 s2, s7, s13 WEB-901/902). Templates and the
// stylesheet are compiled into the binary with embed.FS. Each page gets its own html/template set
// (layout.html plus the page file), so a "body" block of one page never clashes with another.
// A parse error is kept in pageTemplatesErr; New returns it, so a broken build fails at startup.

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io"
	"net/http"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static/app.css static/favicon.svg
var staticFS embed.FS

// pageFiles maps each page name to its body template file.
var pageFiles = map[string]string{
	"login":     "templates/login.html",
	"message":   "templates/message.html",
	"status":    "templates/status.html",
	"runs":      "templates/runs.html",
	"run":       "templates/run.html",
	"decisions": "templates/decisions.html",
	"settings":  "templates/settings.html",
	"restore":   "templates/restore.html",
	"reports":   "templates/reports.html",
	"notsetup":  "templates/notsetup.html",
	"folder":    "templates/folder.html",
	"check":     "templates/check.html",
}

// pageTemplates holds the parsed set of each page; pageTemplatesErr is the parse error, if any.
var pageTemplates, pageTemplatesErr = parsePageTemplates()

func parsePageTemplates() (map[string]*template.Template, error) {
	out := make(map[string]*template.Template, len(pageFiles))
	for name, file := range pageFiles {
		t, err := template.ParseFS(templateFS, "templates/layout.html", file)
		if err != nil {
			return nil, fmt.Errorf("web: template %s: %w", name, err)
		}
		out[name] = t
	}
	return out, nil
}

// layoutData is what layout.html needs on every page: the title and the nav (empty when anonymous).
type layoutData struct {
	Title   string
	Nav     []navItem
	Refresh string // meta refresh seconds; "" for none (F39)
}

// RoleName is the role in the top bar: "Admin" when the menu has Settings, else "User".
func (l layoutData) RoleName() string {
	if len(l.Nav) > 0 && l.Nav[len(l.Nav)-1].Href == "/settings" {
		return "Admin"
	}
	return "User"
}

// navItem is one link of the layout nav (17 s7): label and href.
type navItem struct {
	Label string
	Href  string
}

// navFor returns the layout nav links for a role: "" (anonymous) gets none, a viewer gets the
// read-only pages, an admin also gets Settings (17 s6.7, s7). The slice is new on every call.
func navFor(role string) []navItem {
	var viewer = []navItem{
		{"Dashboard", "/status"},
		{"Backup History", "/runs"},
		{"Problems", "/decisions"},
		{"Restore", "/restore"},
		{"Reports", "/reports"},
	}
	switch role {
	case roleViewer:
		return viewer
	case roleAdmin:
		return append(viewer, navItem{"Settings", "/settings"})
	}
	return nil
}

// renderPage runs the page's layout into a buffer. Nothing is written to the client until the whole
// page has rendered, so a template error can still become a 500 page.
func renderPage(page string, data any) ([]byte, error) {
	if pageTemplatesErr != nil {
		return nil, pageTemplatesErr
	}
	t, ok := pageTemplates[page]
	if !ok {
		return nil, fmt.Errorf("web: no template for page %q", page)
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout.html", data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeHTMLPage writes an already rendered HTML page with its status code.
func writeHTMLPage(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// messageData is the data of message.html: the shared notice and error page (17 s6.3).
type messageData struct {
	layoutData
	Lines    []string
	LinkHref string
	LinkText string
}

// writeMessage writes m with its status code through the shared layout. If the template cannot be
// rendered, the status code and the title still go out as plain text.
func writeMessage(w http.ResponseWriter, m message) {
	if m.LinkHref == "" {
		m.LinkHref, m.LinkText = "/status", "Back to the dashboard"
	}
	var nav []navItem // none for a visitor who is not logged in
	if rw, ok := w.(*roleWriter); ok {
		nav = navFor(rw.role)
	}
	body, err := renderPage("message", messageData{
		layoutData: layoutData{Title: m.Title, Nav: nav},
		Lines:      m.Lines,
		LinkHref:   m.LinkHref,
		LinkText:   m.LinkText,
	})
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(m.Code)
		_, _ = io.WriteString(w, m.Title+"\n")
		return
	}
	writeHTMLPage(w, m.Code, body)
}
