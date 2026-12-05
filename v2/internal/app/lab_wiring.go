package app

// Lab wiring: how the composition root honours the lab settings file (docs/HARNESS.md section 1, "The lab
// settings contract"). Every branch here starts from lab.Current / lab.Active, which in a release build
// (no testseams tag) always report "no lab", so none of it can run there (internal/lab/lab_release_test.go).

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"aam/internal/clockcheck"
	"aam/internal/cloud"
	"aam/internal/config"
	"aam/internal/core/target"
	"aam/internal/lab"
	"aam/internal/mail"
	"aam/internal/nas"
	"aam/internal/paths"
	"aam/internal/winsys"
)

var labApplyOnce sync.Once

// LabInit loads the lab file of this process, if one is named, and gives every Windows object its lab name
// (service, watchdog task, Event Log source, firewall rule) and the shutdown stand-in, before anything uses
// them. It returns (nil, nil) without a lab (always, in a release build) and an error for a lab file that is
// named but unreadable or refused: the caller must then refuse to start. It is safe to call more than once.
func LabInit() (*lab.Settings, error) {
	s, err := lab.Current()
	if err != nil || s == nil {
		return nil, err
	}
	labApplyOnce.Do(func() {
		winsys.ServiceName = s.ServiceName
		winsys.TaskName = s.TaskName
		winsys.EventSource = s.ServiceName
		winsys.FirewallRule = s.FirewallRule()
		winsys.LegacyServiceAccount = ""
		winsys.SetLabShutdown(s.ShutdownExe)
	})
	return s, nil
}

// ResolvePaths is paths.Resolve with the lab file applied: in a lab, Root is the lab home and Bin the folder
// of the running program. A bad lab file is an error, never a fall back to %ProgramData%\AAM.
func ResolvePaths() (paths.Paths, error) {
	s, err := LabInit()
	if err != nil {
		return paths.Paths{}, err
	}
	if s == nil {
		return paths.Resolve()
	}
	bin, err := paths.ExeDir()
	if err != nil {
		return paths.Paths{}, err
	}
	if err := lab.CheckPath("program folder", bin); err != nil {
		return paths.Paths{}, fmt.Errorf("LAB BUILD: %w", err)
	}
	return paths.New(s.Home, bin), nil
}

// LabConfig applies the lab to a loaded configuration: the dashboard listens on the lab port, and a source
// folder in production's folders is refused. Without a lab it returns cfg unchanged. The result is a
// shallow copy; cfg is not changed.
func LabConfig(cfg *config.Config) (*config.Config, error) {
	s := lab.Active()
	if s == nil || cfg == nil {
		return cfg, nil
	}
	if err := lab.CheckPath("source.path", cfg.Source.Path); err != nil {
		return nil, fmt.Errorf("LAB BUILD: %w", err)
	}
	c := *cfg
	c.Dashboard.Listen = s.Listen(cfg.Dashboard.Listen)
	return &c, nil
}

// CloudTarget builds the cloud target from o, the options the caller would give cloud.New: the GCS target,
// or in a lab with cloud_root set the bucket stand-in (a local folder behind the same named remote,
// cloud.Local, which checks the stored key exactly as the GCS target does).
func CloudTarget(o cloud.Options) (target.Target, error) {
	if s := lab.Active(); s != nil && s.CloudRoot != "" {
		return cloud.NewLocal(s.CloudRoot, o)
	}
	return cloud.New(o), nil
}

// ClockChecker is the internet time checker: Google (clockcheck.New), or in a lab with nettime_url set the
// lab time server, checked against nettime_ca at the program's clock now.
func ClockChecker(now func() time.Time, proxy string) *clockcheck.Checker {
	if s := lab.Active(); s != nil && s.NettimeURL != "" {
		return clockcheck.NewWithServer(s.NettimeURL, s.NettimeRoots(), now)
	}
	return clockcheck.NewWithProxy(proxy)
}

// MailSend is the notifier's send function: mail.Send, or in a lab with mail_ca set mail.Send checking the
// mail server against the lab CA. The SMTP host and port are the configuration's, as in production.
func MailSend() func(context.Context, mail.Settings, string, mail.Mail) mail.Result {
	s := lab.Active()
	if s == nil || s.MailRoots() == nil {
		return nil // notify's default, mail.Send
	}
	roots := s.MailRoots()
	return func(ctx context.Context, ms mail.Settings, pw string, m mail.Mail) mail.Result {
		ms.RootCAs = roots
		return mail.Send(ctx, ms, pw, m)
	}
}

// labNASDeps applies the lab to the nas target's side-effect seams (d is already filled by the caller or
// the app). Without a lab it returns d unchanged.
//
//   - nas_local_ok: the TEST-NET-1 address (192.0.2.0/24) the harness puts the NAS stand-in on is dropped
//     from this machine's address list, so the target guard (AAM-DST-07) and the shutdown step see the lab
//     NAS as another machine. Loopback, every other address and the computer name stay local, so the
//     product's "never shut down this machine" rule still holds for them.
//   - wake_addr: every wake packet goes to wake_addr (a loopback host:port) instead of broadcast:9; with no
//     wake_addr the send is refused. A lab never sends a broadcast.
//   - shutdown_exe: the NAS shutdown runs winsys.RunSystemTool("shutdown", the product's exact arguments);
//     in a lab build winsys starts the stand-in instead (LabInit, winsys.SetLabShutdown) or refuses.
func labNASDeps(d nas.Deps) nas.Deps {
	s := lab.Active()
	if s == nil {
		return d
	}
	if s.NASLocalOK {
		inner := d.LocalAddrs
		if inner == nil {
			inner = nasSystemLocalAddrs
		}
		d.LocalAddrs = func() ([]net.IP, string, error) {
			ips, host, err := inner()
			out := ips[:0:0]
			for _, ip := range ips {
				if !lab.IsLabNASAddr(ip) {
					out = append(out, ip)
				}
			}
			return out, host, err
		}
	}
	wake := s.WakeAddr
	send := d.SendUDP
	if send == nil {
		send = sendUDP
	}
	d.SendUDP = func(_ string, payload []byte) error {
		if wake == "" {
			return errors.New("LAB BUILD: no wake_addr; a lab never sends a broadcast wake packet")
		}
		return send(wake, payload)
	}
	return d
}

// nasSystemLocalAddrs is this machine's addresses and host name (as the nas target's own default).
func nasSystemLocalAddrs() ([]net.IP, string, error) {
	name, err := os.Hostname()
	if err != nil {
		return nil, "", err
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, name, err
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok {
			ips = append(ips, ipn.IP)
		}
	}
	return ips, name, nil
}

// sendUDP sends one datagram to addr (the lab wake address, a loopback host:port).
func sendUDP(addr string, payload []byte) error {
	raddr, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return err
	}
	conn, err := net.DialUDP("udp4", nil, raddr)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_, err = conn.Write(payload)
	return err
}
