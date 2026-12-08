package web

// GET /health (17 s6.14). Public and reachable when not set up or broken: it reads the heartbeat
// file and the reader pool only, never the cookie.

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/paths"
)

// HealthHeartbeatMax is the newest heartbeat age that still counts as healthy (17 s6.14, PROPOSED-ADD, 03 s14).
const HealthHeartbeatMax = 5 * time.Minute

// healthPingTimeout bounds the database ping of /health (17 s6.14).
const healthPingTimeout = 2 * time.Second

// healthBody is the JSON body of GET /health. Field order is the order of 17 s6.14.
type healthBody struct {
	Service       string `json:"service"`
	HeartbeatAgeS int64  `json:"heartbeat_age_s"`
	DB            string `json:"db"`
}

// healthHandler answers 200 when the heartbeat is fresh and the database answers, else 503.
func healthHandler(d ServerDeps) http.Handler {
	now := clockOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		age, readable := heartbeatAge(d.Paths, now())

		dbOK := false
		if d.Store != nil {
			ctx, cancel := context.WithTimeout(r.Context(), healthPingTimeout)
			dbOK = d.Store.Ping(ctx) == nil
			cancel()
		}

		ageS := int64(-1)
		if readable {
			ageS = floorSeconds(age)
		}
		code := http.StatusServiceUnavailable
		if readable && age >= 0 && age < HealthHeartbeatMax && dbOK {
			code = http.StatusOK
		}

		body := healthBody{Service: "ok", HeartbeatAgeS: ageS, DB: "error"}
		if dbOK {
			body.DB = "ok"
		}
		b, err := json.Marshal(body)
		if err != nil {
			writeMessage(w, programErrorMessage())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write(append(b, '\n'))
	})
}

// heartbeatAge returns now minus the "at" of run\heartbeat (17 s6.14). When the JSON does not parse
// the file mtime is used. readable=false when the file cannot be read at all.
func heartbeatAge(p paths.Paths, now time.Time) (age time.Duration, readable bool) {
	raw, err := os.ReadFile(p.Heartbeat())
	if err != nil {
		return 0, false
	}
	var hb struct {
		At string `json:"at"`
	}
	if json.Unmarshal(raw, &hb) == nil {
		if at, err := buildinfo.ParseTS(hb.At); err == nil {
			return now.Sub(at), true
		}
	}
	info, err := os.Stat(p.Heartbeat())
	if err != nil {
		return 0, false
	}
	return now.Sub(info.ModTime()), true
}

// floorSeconds is the whole seconds of d, rounded toward minus infinity.
func floorSeconds(d time.Duration) int64 {
	return int64(math.Floor(d.Seconds()))
}

// staticCSSHandler is GET /static/app.css (17 s6.14): the embedded stylesheet. It is public and
// reachable before setup (gateExempt). The Cache-Control header comes from the security headers
// middleware, which is the only place that sets it.
func staticCSSHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		css, err := staticFS.ReadFile("static/app.css")
		if err != nil {
			writeMessage(w, programErrorMessage())
			return
		}
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(css)
	})
}

// faviconHandler is GET /static/favicon.svg: the tab icon. Public, like the stylesheet.
func faviconHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		icon, err := staticFS.ReadFile("static/favicon.svg")
		if err != nil {
			writeMessage(w, programErrorMessage())
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(icon)
	})
}
