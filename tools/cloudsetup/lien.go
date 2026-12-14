package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Delete protection: a lien on the project with the restriction resourcemanager.projects.delete. While it is there,
// nobody can delete the project (and with it the backups) by mistake; the lien must be removed first.
//
// This is the ONE place where the tool does not use a gcloud command: liens are only in "gcloud alpha
// resource-manager liens", and the kit's gcloud has no alpha component (the bundled Python cannot add one). So the
// tool asks gcloud for an access token (gcloud auth print-access-token, never logged, never shown) and calls the Cloud
// Resource Manager v3 API itself: GET and POST https://cloudresourcemanager.googleapis.com/v3/liens.

const (
	LienOrigin      = "aam-cloud-setup"
	LienReason      = "AAM Backup keeps the client's backups in this project. Remove this lien only to delete the project on purpose."
	LienRestriction = "resourcemanager.projects.delete"
	crmBase         = "https://cloudresourcemanager.googleapis.com/v3/"
)

// LienAPI calls the lien API with a token from gcloud.
type LienAPI struct {
	G      *Gcloud
	Base   string // crmBase; a test server in tests
	Client *http.Client
}

type Lien struct {
	Name         string   `json:"name,omitempty"`
	Parent       string   `json:"parent"`
	Restrictions []string `json:"restrictions"`
	Reason       string   `json:"reason"`
	Origin       string   `json:"origin"`
}

func (l *LienAPI) token(ctx context.Context) (string, error) {
	out, err := l.G.Run(ctx, []string{"auth", "print-access-token"}, RunOpt{Secret: true})
	if err != nil {
		return "", err
	}
	t := strings.TrimSpace(string(out))
	if t == "" {
		return "", fmt.Errorf("gcloud gave no access token")
	}
	return t, nil
}

func (l *LienAPI) call(ctx context.Context, method, path string, body any, out any) error {
	tok, err := l.token(ctx)
	if err != nil {
		return err
	}
	base := l.Base
	if base == "" {
		base = crmBase
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c := l.Client
	if c == nil {
		c = &http.Client{Timeout: 60 * time.Second}
	}
	start := time.Now()
	shown := method + " " + base + strings.SplitN(path, "?", 2)[0]
	resp, err := c.Do(req)
	if err != nil {
		l.G.Log.Printf("FAILED %s (Resource Manager API, token from gcloud)   [%.1fs] %v", shown, time.Since(start).Seconds(), err)
		return fmt.Errorf("%s: %v", shown, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
				Status  string `json:"status"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		msg := Scrub(e.Error.Message)
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		l.G.Log.Printf("FAILED %s (Resource Manager API, token from gcloud)   [HTTP %d, %.1fs] %s", shown, resp.StatusCode, time.Since(start).Seconds(), msg)
		return fmt.Errorf("%s: HTTPError %d: %s %s", shown, resp.StatusCode, e.Error.Status, msg)
	}
	l.G.Log.Printf("OK     %s (Resource Manager API, token from gcloud)   [%.1fs]", shown, time.Since(start).Seconds())
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// parent is "projects/<project number>": the lien API documents the number.
func (l *LienAPI) parent(ctx context.Context, project string) (string, error) {
	out, err := l.G.Run(ctx, []string{"projects", "describe", project, "--format=value(projectNumber)"}, RunOpt{})
	if err != nil {
		return "", err
	}
	n := strings.TrimSpace(string(out))
	if n == "" {
		return "", fmt.Errorf("gcloud did not give the number of the project %s", project)
	}
	return "projects/" + n, nil
}

// List returns the liens of the project and the parent name.
func (l *LienAPI) list(ctx context.Context, project string) ([]Lien, string, error) {
	par, err := l.parent(ctx, project)
	if err != nil {
		return nil, "", err
	}
	var r struct {
		Liens []Lien `json:"liens"`
	}
	err = l.call(ctx, http.MethodGet, "liens?parent="+url.QueryEscape(par), nil, &r)
	return r.Liens, par, err
}

// List returns the liens of the project.
func (l *LienAPI) List(ctx context.Context, project string) ([]Lien, error) {
	ls, _, err := l.list(ctx, project)
	return ls, err
}

// Ours returns the liens that block the deletion of the project (ours or another one).
func blocking(ls []Lien) []Lien {
	var out []Lien
	for _, x := range ls {
		for _, r := range x.Restrictions {
			if r == LienRestriction {
				out = append(out, x)
				break
			}
		}
	}
	return out
}

// Ensure puts our lien on the project when no lien blocks the deletion yet.
func (l *LienAPI) Ensure(ctx context.Context, project string) (bool, error) {
	ls, par, err := l.list(ctx, project)
	if err != nil {
		return false, err
	}
	if len(blocking(ls)) > 0 {
		return false, nil
	}
	err = l.call(ctx, http.MethodPost, "liens", Lien{Parent: par, Restrictions: []string{LienRestriction}, Reason: LienReason, Origin: LienOrigin}, nil)
	return err == nil, err
}

// Protected says whether a lien blocks the deletion of the project.
func (l *LienAPI) Protected(ctx context.Context, project string) (bool, error) {
	ls, err := l.List(ctx, project)
	return len(blocking(ls)) > 0, err
}

// RemoveOurs removes the liens that this tool made (origin aam-cloud-setup). It returns how many.
func (l *LienAPI) RemoveOurs(ctx context.Context, project string) (int, error) {
	ls, err := l.List(ctx, project)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, x := range blocking(ls) {
		if x.Origin != LienOrigin || x.Name == "" {
			continue
		}
		if err := l.call(ctx, http.MethodDelete, x.Name, nil, nil); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
