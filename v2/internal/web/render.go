package web

// Embedded templates and the shared page layout (17 s2, s7, s13 WEB-901/902). Templates and the
// stylesheet are compiled into the binary with embed.FS. Each page gets its own html/template set
// (layout.html plus the page file), so a "body" block of one page never clashes with another.
// A parse error is kept in pageTemplatesErr; New returns it, so a broken build fails at startup.

import (
	"bytes"
	"context"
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
	"login":      "templates/login.html",
	"account":    "templates/account.html",
	"confirm":    "templates/confirm.html",
	"users":      "templates/users.html",
	"useraction": "templates/useraction.html",
	"audit":      "templates/audit.html",
	"reportmail": "templates/reportmail.html",
	"message":    "templates/message.html",
	"status":     "templates/status.html",
	"runs":       "templates/runs.html",
	"run":        "templates/run.html",
	"decisions":  "templates/decisions.html",
	"settings":   "templates/settings.html",
	"restore":    "templates/restore.html",
	"reports":    "templates/reports.html",
	"notsetup":   "templates/notsetup.html",
	"folder":     "templates/folder.html",
	"check":      "templates/check.html",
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

// layoutData is what layout.html needs on every page: the title, the nav (empty when anonymous) and the person.
type layoutData struct {
	Title   string
	Nav     []navItem
	Refresh string // meta refresh seconds; "" for none (F39)
	Who     string // the logged-in person's name
	Role    string // roleAdmin or roleViewer
}

// RoleName is the role in the top bar: "Admin" or "User".
func (l layoutData) RoleName() string {
	if l.Role == roleAdmin {
		return "Admin"
	}
	return "User"
}

// layoutFor is the layout of a page for the logged-in person of ctx.
func layoutFor(ctx context.Context, title string) layoutData {
	c, _ := claimsOf(ctx)
	return layoutData{Title: title, Nav: navFor(c.Role), Who: c.Name, Role: c.Role}
}

// layoutOfWriter is layoutFor for a page that has no request at hand: w carries the session.
func layoutOfWriter(w http.ResponseWriter, title string) layoutData {
	if rw, ok := w.(*roleWriter); ok {
		return layoutData{Title: title, Nav: navFor(rw.claims.Role), Who: rw.claims.Name, Role: rw.claims.Role}
	}
	return layoutData{Title: title, Nav: navFor(roleAdmin), Role: roleAdmin}
}

// navItem is one link of the layout nav (17 s7): label and href.
type navItem struct {
	Label string
	Href  string
}

// navFor returns the layout nav links for a role: "" (anonymous) gets none, a User gets the pages a User may
// open, an Admin also gets the Admin pages (17 s6.7, s7, P281). The slice is new on every call.
func navFor(role string) []navItem {
	switch role {
	case roleViewer:
		return []navItem{
			{"Dashboard", "/status"},
			{"Backup History", "/runs"},
			{"Problems", "/decisions"},
			{"Reports", "/reports"},
		}
	case roleAdmin:
		return []navItem{
			{"Dashboard", "/status"},
			{"Backup History", "/runs"},
			{"Problems", "/decisions"},
			{"Restore", "/restore"},
			{"Reports", "/reports"},
			{"Users", "/users"},
			{"Audit Trail", "/audit"},
			{"Settings", "/settings"},
		}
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
	layout := layoutData{Title: m.Title} // no nav for a visitor who is not logged in
	if rw, ok := w.(*roleWriter); ok {
		layout = layoutData{Title: m.Title, Nav: navFor(rw.claims.Role), Who: rw.claims.Name, Role: rw.claims.Role}
		if rw.claims.MustChange {
			layout.Nav = nil
		}
	}
	body, err := renderPage("message", messageData{
		layoutData: layout,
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
