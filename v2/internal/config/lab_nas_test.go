package config

import (
	"net"
	"strings"
	"testing"
)

// labNASEnv is an environment where the NAS stand-in's TEST-NET-1 address sits on this machine (on its
// loopback adapter), as in the harness, plus loopback itself and an ordinary address.
func labNASEnv() Env {
	return Env{
		PathExists: func(string) (bool, error) { return true, nil },
		LocalNames: func() []string { return []string{"localhost", "labbox"} },
		LocalIPs: func() []net.IP {
			return dropLabNASAddrs([]net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("192.0.2.10"), net.ParseIP("192.168.1.50")})
		},
	}
}

// natProblem returns the "nas.path must not be this machine" error text, or "".
func natProblem(host string, env Env) string {
	c := Default()
	c.SchemaVersion = 1
	c.FirmName = "x"
	c.Source = Source{Mode: "whole_drive", Path: `D:\x`}
	c.Cloud.Bucket = "b"
	c.Notifications.SMTPUsername, c.Notifications.Sender = "a@lab.invalid", "a@lab.invalid"
	c.Notifications.Alerts = []string{"a@lab.invalid"}
	n := defaultNAS()
	n.Path = `\\` + host + `\share\main`
	c.NAS = &n
	for _, p := range Validate(&c, env) {
		if p.Key == "nas.path" && strings.Contains(p.Msg, "must not be this machine") {
			return p.Msg
		}
	}
	return ""
}

// TestLabNASAddrRefusedWithoutLab: with no lab active (always the case in a release build, where
// lab.Active is nil whatever the environment says), a NAS on 192.0.2.x that is on this machine is refused,
// like loopback and the computer name.
func TestLabNASAddrRefusedWithoutLab(t *testing.T) {
	env := labNASEnv()
	for _, host := range []string{"192.0.2.10", "127.0.0.1", "labbox"} {
		if natProblem(host, env) == "" {
			t.Errorf("NAS host %s accepted although it is this machine", host)
		}
	}
	if natProblem("192.168.1.77", env) != "" {
		t.Error("another machine refused")
	}
}
