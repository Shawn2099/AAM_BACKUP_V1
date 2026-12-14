package web

// Every link and form that a page shows to a role leads to a route that the role may use. The pages are those of
// every demo state, followed link by link from the dashboard.

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var (
	rrHref = regexp.MustCompile(`<a\b[^>]*?\shref="([^"]*)"`)
	rrForm = regexp.MustCompile(`<form\b[^>]*>`)
	rrAttr = regexp.MustCompile(`\s(method|action)="([^"]*)"`)
)

// rrTable matches a method and path against the real route table without running a handler.
func rrTable() (*http.ServeMux, map[string]access) {
	mux, levels := http.NewServeMux(), map[string]access{}
	for _, r := range routeTable(ServerDeps{}) {
		mux.Handle(r.Pattern, http.NotFoundHandler())
		levels[r.Pattern] = r.Access
	}
	return mux, levels
}

func TestEveryLinkAndFormFitsTheRole(t *testing.T) {
	mux, levels := rrTable()
	check := func(t *testing.T, role, from, method, raw string) {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("%s: bad address %q", from, raw)
		}
		path := u.Path
		if path == "" {
			return // a link inside the page
		}
		_, pattern := mux.Handler(httptest.NewRequest(method, "https://"+srvHost+path, nil))
		a, ok := levels[pattern]
		switch {
		case !ok:
			t.Errorf("%s (%s): %s %s is no route", from, role, method, raw)
		case role == roleViewer && (a == accessAdmin || a == accessAdminFresh):
			t.Errorf("%s: a User is offered %s %s, an Admin route", from, method, raw)
		}
	}
	for _, s := range dsStates() {
		t.Run(s.name, func(t *testing.T) {
			mode, now := s.mode, s.now
			if mode == "" {
				mode = "fy"
			}
			if now.IsZero() {
				now = dsNov
			}
			toml, _ := hstConfig(t, mode, !s.noNAS)
			e := hdEnv(t, toml, now)
			if s.nas != "" && e.env.Config.NAS != nil {
				e.env.Config.NAS.Schedule = s.nas
			}
			s.seed(dsEnv{t: t, env: e.env, now: now})
			for _, role := range []struct {
				name string
				sess hdSess
			}{{roleViewer, hdViewer}, {roleAdmin, hdAdmin}} {
				queue := []string{"/status", "/runs", "/account", "/report-email/weekly"}
				if role.name == roleAdmin {
					u, err := e.env.DB.UserByNameKey(context.Background(), "User")
					if err != nil {
						t.Fatal(err)
					}
					queue = append(queue, "/settings", "/settings/folder", "/users", "/audit", "/restore",
						"/users/"+hdID(u.ID)+"/reset", "/users/"+hdID(u.ID)+"/rename", "/users/"+hdID(u.ID)+"/remove")
				}
				seen, shapes, opened := map[string]bool{}, map[string]int{}, 0
				for len(queue) > 0 {
					page := queue[0]
					queue = queue[1:]
					if seen[page] {
						continue
					}
					seen[page] = true
					// Many rows of one kind of page are the same page: open three of each.
					shape := regexp.MustCompile(`\d+`).ReplaceAllString(page, "N")
					if shapes[shape]++; shapes[shape] > 3 || strings.HasPrefix(page, "/reports/") || strings.HasPrefix(page, "/static/") ||
						strings.HasPrefix(page, "/settings/folder?") {
						continue
					}
					rec := hdDo(t, e, role.sess, http.MethodGet, page, nil, "")
					if rec.Code == http.StatusSeeOther {
						continue
					}
					if rec.Code != http.StatusOK {
						t.Errorf("%s: %s answers %d", role.name, page, rec.Code)
						continue
					}
					body := rec.Body.String()
					opened++
					for _, m := range rrHref.FindAllStringSubmatch(body, -1) {
						link := html.UnescapeString(m[1])
						if !strings.HasPrefix(link, "/") {
							if link != "" && !strings.HasPrefix(link, "#") && !strings.HasPrefix(link, "?") &&
							link != "https://console.cloud.google.com/storage/browser" { // P298
								t.Errorf("%s: unexpected link %q", page, link)
							}
							continue
						}
						check(t, role.name, page, http.MethodGet, link)
						queue = append(queue, strings.SplitN(link, "#", 2)[0])
					}
					for _, tag := range rrForm.FindAllString(body, -1) {
						method, action := http.MethodGet, strings.SplitN(page, "?", 2)[0]
						for _, a := range rrAttr.FindAllStringSubmatch(tag, -1) {
							if a[1] == "method" {
								method = strings.ToUpper(a[2])
							} else {
								action = html.UnescapeString(a[2])
							}
						}
						check(t, role.name, page, method, action)
					}
				}
				if opened < 6 {
					t.Errorf("%s: only %d pages opened", role.name, opened)
				}
			}
		})
	}
}
