package config

import (
	"net/url"
	"strings"
)

// ReduceForLog returns value as it may be written to the settings history and the support bundle (F21). The
// healthcheck URL keeps scheme and host only (its path is the secret token); the proxy loses its user and
// password. Every other key is returned unchanged.
func ReduceForLog(key, value string) string {
	switch key {
	case "notifications.healthcheck_url":
		return reduceURL(value, true)
	case "network.proxy":
		return reduceURL(value, false)
	}
	return value
}

func reduceURL(v string, hidePath bool) string {
	if strings.TrimSpace(v) == "" {
		return v
	}
	raw := v
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "<redacted>"
	}
	out := ""
	if strings.Contains(v, "://") {
		out = u.Scheme + "://"
	}
	out += u.Host
	if hidePath && (u.Path != "" && u.Path != "/" || u.RawQuery != "") {
		out += "/<redacted>"
	}
	if u.User != nil {
		out += " (credentials removed)"
	}
	return out
}
