//go:build sim && windows

// Command aamsim-standin is NOT THE PRODUCT. It is a small scheduled stand-in used by `aamsim run --dry`
// so that the harness's actors, the time-lapse and the cleanup can be seen working end to end before the
// lab build of the product exists (H2). It reads the lab settings file the way a lab build would (lab
// date from the offset file, internet time from the local server, NAS on this machine, shutdown through
// the stand-in), and at each scheduled point does a plain rclone sync and writes flow-trace records in
// the format of docs/SIMULATION.md 3.1a. It has none of the product's rules (no snapshot, no guards, no
// year handling, no retries). It runs as a Windows service under the lane's lab service name, so the
// server actor's power cut and service control act on it exactly as they will on the lab product.
//
//	aamsim-standin -lab <lab.toml> -cfg <standin.json>          (console)
//	sc.exe create AamLab_L00 binPath= "...aamsim-standin.exe -lab ... -cfg ..."  (service)
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows/svc"

	"aam/internal/buildinfo"
	"aam/internal/sim/labca"
	"aam/internal/sim/labfile"
	"aam/internal/sim/mailsink"
	"aam/internal/sim/wake"
)

// Config is standin.json, written by aamsim.
type Config struct {
	Schedules  []Schedule `json:"schedules"`
	WinStart   string     `json:"window_start"`
	WinEnd     string     `json:"window_end"`
	Source     string     `json:"source"`
	Rclone     string     `json:"rclone"`
	NASIP      string     `json:"nas_ip"`
	NASShare   string     `json:"nas_share"`
	NASUser    string     `json:"nas_user"`
	NASMAC     string     `json:"nas_mac"`
	Secrets    string     `json:"secrets"` // lab_secrets.json
	MailAddr   string     `json:"mail_addr"`
	MailTo     []string   `json:"mail_to"`
	Wake       bool       `json:"wake"`
	Shutdown   bool       `json:"shutdown"`
	WakeWaitS  int        `json:"wake_wait_s"`
	ServiceNam string     `json:"service_name"`
}

// Schedule is one nightly start.
type Schedule struct {
	Target string `json:"target"`
	At     string `json:"at"`
}

type secrets struct {
	NASPassword  string `json:"nas_password"`
	MailUser     string `json:"mail_user"`
	MailPassword string `json:"mail_password"`
}

type standin struct {
	lab    labfile.Settings
	cfg    Config
	log    *os.File
	boot   string
	seq    int64
	mu     sync.Mutex
	state  map[string]bool // occurrences done
	smbEnv []string        // rclone SMB backend settings for the NAS (password obscured)
}

func main() {
	labPath := flag.String("lab", "", "lab settings file")
	cfgPath := flag.String("cfg", "", "standin.json")
	flag.Parse()
	s, err := load(*labPath, *cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aamsim-standin:", err)
		os.Exit(2)
	}
	isSvc, _ := svc.IsWindowsService()
	if isSvc {
		_ = svc.Run(s.cfg.ServiceNam, &handler{s: s})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.loop(ctx)
}

type handler struct{ s *standin }

func (h *handler) Execute(_ []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	st <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { h.s.loop(ctx); close(done) }()
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for c := range req {
		switch c.Cmd {
		case svc.Interrogate:
			st <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			st <- svc.Status{State: svc.StopPending}
			cancel()
			select {
			case <-done:
			case <-time.After(20 * time.Second):
			}
			return false, 0
		}
	}
	cancel()
	return false, 0
}

func load(labPath, cfgPath string) (*standin, error) {
	lab, err := labfile.Load(labPath)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, err
	}
	// Safety: the stand-in only ever talks to a TEST-NET-1 NAS on this machine and only through the
	// shutdown stand-in.
	if ip := net.ParseIP(cfg.NASIP); ip == nil || !strings.HasPrefix(cfg.NASIP, "192.0.2.") {
		return nil, fmt.Errorf("nas_ip %q is not a stand-in address", cfg.NASIP)
	}
	if strings.EqualFold(filepath.Base(lab.ShutdownExe), "shutdown.exe") || lab.ShutdownExe == "" {
		return nil, fmt.Errorf("shutdown_exe %q is not the stand-in", lab.ShutdownExe)
	}
	if err := os.MkdirAll(filepath.Join(lab.Home, "trace"), 0o755); err != nil {
		return nil, err
	}
	lf, err := os.OpenFile(filepath.Join(lab.Home, "standin.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	bb := make([]byte, 6)
	_, _ = rand.Read(bb)
	s := &standin{lab: lab, cfg: cfg, log: lf, boot: hex.EncodeToString(bb), state: map[string]bool{}}
	if b, err := os.ReadFile(s.statePath()); err == nil {
		_ = json.Unmarshal(b, &s.state)
	}
	s.logf("LAB STAND-IN (not the product) lane %s starts, boot %s", lab.Lane, s.boot)
	return s, nil
}

func (s *standin) statePath() string { return filepath.Join(s.lab.Home, "standin_state.json") }

func (s *standin) logf(f string, a ...any) {
	fmt.Fprintf(s.log, "%s real=%s %s\n", buildinfo.TS(s.now()), time.Now().Format(time.RFC3339), fmt.Sprintf(f, a...))
}

// now is the program's date: real clock + the offset file (missing or bad file: offset 0 and a log line).
func (s *standin) now() time.Time {
	off, err := labfile.ReadOffset(s.lab.ClockOffsetFile)
	if err != nil {
		fmt.Fprintf(s.log, "offset file: %v (using 0)\n", err)
		off = 0
	}
	return time.Now().Add(off).In(buildinfo.IST())
}

type rec struct {
	TS      string         `json:"ts"`
	Seq     int64          `json:"seq"`
	Boot    string         `json:"boot"`
	Step    string         `json:"step"`
	Edge    string         `json:"edge"`
	Occ     string         `json:"occ,omitempty"`
	Target  string         `json:"target,omitempty"`
	FY      string         `json:"fy,omitempty"`
	Outcome string         `json:"outcome,omitempty"`
	Reason  string         `json:"reason,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
}

func (s *standin) trace(r rec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.now()
	s.seq++
	r.TS, r.Seq, r.Boot = t.Format("2006-01-02T15:04:05.000Z07:00"), s.seq, s.boot
	b, _ := json.Marshal(r)
	f, err := os.OpenFile(filepath.Join(s.lab.Home, "trace", t.Format("2006-01-02")+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		s.logf("trace: %v", err)
		return
	}
	_, _ = f.Write(append(b, '\n'))
	_ = f.Sync()
	f.Close()
}

func hhmm(s string) (int, int) {
	var h, m int
	_, _ = fmt.Sscanf(s, "%d:%d", &h, &m)
	return h, m
}

func at(day time.Time, s string) time.Time {
	h, m := hhmm(s)
	return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, buildinfo.IST())
}

func (s *standin) loop(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		now := s.now()
		for _, sc := range s.cfg.Schedules {
			day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, buildinfo.IST())
			o := at(day, sc.At)
			if now.Before(o) {
				o = o.AddDate(0, 0, -1)
			}
			end := at(o, s.cfg.WinEnd)
			if !end.After(o) {
				end = end.AddDate(0, 0, 1)
			}
			key := sc.Target + "@" + o.Format("2006-01-02T15:04")
			s.mu.Lock()
			done := s.state[key]
			s.mu.Unlock()
			if done || !now.Before(end) {
				continue
			}
			s.trace(rec{Step: "S0", Edge: "start"})
			s.trace(rec{Step: "S0", Edge: "end", Outcome: "ok", Data: map[string]any{"queued": key}})
			s.mu.Lock()
			s.state[key] = true
			b, _ := json.Marshal(s.state)
			s.mu.Unlock()
			_ = labfile.WriteAtomic(s.statePath(), b)
			s.occurrence(ctx, sc.Target, key)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *standin) occurrence(ctx context.Context, target, occ string) {
	s.logf("occurrence %s starts", occ)
	step := func(name string, fn func() (string, string, map[string]any)) bool {
		s.trace(rec{Step: name, Edge: "start", Occ: occ, Target: target})
		out, reason, data := fn()
		s.trace(rec{Step: name, Edge: "end", Occ: occ, Target: target, Outcome: out, Reason: reason, Data: data})
		return out == "ok" || out == "skip"
	}
	var summary []string
	note := func(f string, a ...any) { summary = append(summary, fmt.Sprintf(f, a...)) }
	finish := func() {
		step("S10", func() (string, string, map[string]any) {
			err := s.mail(fmt.Sprintf("[LAB STAND-IN] %s %s", target, occ), strings.Join(summary, "\n"))
			if err != nil {
				return "fail", "mail_error", map[string]any{"error": err.Error()}
			}
			return "ok", "", map[string]any{"mail": "sent"}
		})
		s.logf("occurrence %s done: %s", occ, strings.Join(summary, "; "))
	}
	step("S1", func() (string, string, map[string]any) { return "ok", "", map[string]any{"standin": true} })
	if !step("S2", s.clockCheck) {
		note("clock not confirmed: stopped")
		finish()
		return
	}
	step("S3", func() (string, string, map[string]any) { return "ok", "", nil })
	step("S4", func() (string, string, map[string]any) { return "skip", "standin_no_vss", nil })
	unc := `\\` + s.cfg.NASIP + `\` + s.cfg.NASShare
	woken := false
	var dest, versions string
	if target == "nas" {
		ok := step("S5", func() (string, string, map[string]any) {
			o, r, d, w := s.prepareNAS(ctx, unc)
			woken = w
			return o, r, d
		})
		if !ok {
			note("NAS not ready")
			finish()
			return
		}
		dest, versions = ":smb:"+s.cfg.NASShare+"/main", ":smb:"+s.cfg.NASShare+"/_versions/"+s.now().Format("2006-01-02_1504")
	} else {
		if !step("S5", func() (string, string, map[string]any) {
			if _, err := os.Stat(s.lab.CloudRoot); err != nil {
				return "fail", "cloud_unreachable", map[string]any{"error": err.Error()}
			}
			return "ok", "", nil
		}) {
			note("cloud stand-in unreachable")
			finish()
			return
		}
		dest = s.lab.CloudRoot
	}
	step("S6", func() (string, string, map[string]any) { return "ok", "", nil })
	s.trace(rec{Step: "S7", Edge: "start", Occ: occ, Target: target, FY: "whole"})
	passOK := true
	s.trace(rec{Step: "S7a", Edge: "start", Occ: occ, Target: target, FY: "whole"})
	code, cmdline, rerr := s.rclone(ctx, dest, versions)
	out, reason := "ok", ""
	if rerr != nil || code != 0 {
		out, reason, passOK = "fail", fmt.Sprintf("rclone_exit_%d", code), false
	}
	s.trace(rec{Step: "S7a", Edge: "end", Occ: occ, Target: target, FY: "whole", Outcome: out, Reason: reason, Data: map[string]any{"cmd": cmdline, "exit": code}})
	s.trace(rec{Step: "S7f", Edge: "start", Occ: occ, Target: target, FY: "whole"})
	s.trace(rec{Step: "S7f", Edge: "end", Occ: occ, Target: target, FY: "whole", Outcome: out, Reason: reason, Data: map[string]any{"status": map[bool]string{true: "SUCCESS", false: "FAILED"}[passOK]}})
	note("%s pass whole: %s %s", target, out, reason)
	step("S9", func() (string, string, map[string]any) {
		if target != "nas" {
			return "ok", "", nil
		}
		if !s.cfg.Shutdown || !woken || !passOK {
			return "skip", map[bool]string{true: "not_woken_by_us", false: "shutdown_off_or_not_all_good"}[!woken], nil
		}
		args := []string{"/m", `\\` + s.cfg.NASIP, "/s", "/t", "60", "/f", "/c", "AAM Backup finished"}
		c := exec.Command(s.lab.ShutdownExe, args...)
		err := c.Run()
		code := 0
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else if err != nil {
			return "fail", "shutdown_not_run", map[string]any{"error": err.Error()}
		}
		note("shutdown command exit %d", code)
		if code != 0 && code != 1190 {
			return "fail", "shutdown_refused", map[string]any{"exit": code}
		}
		return "ok", "", map[string]any{"exit": code, "args": args}
	})
	s.trace(rec{Step: "S7", Edge: "end", Occ: occ, Target: target, FY: "whole", Outcome: out, Reason: reason})
	finish()
}

func (s *standin) clockCheck() (string, string, map[string]any) {
	if s.lab.NettimeURL == "" {
		return "ok", "", map[string]any{"note": "no nettime_url"}
	}
	pool, err := labca.PoolFromFile(s.lab.NettimeCA)
	if err != nil {
		return "fail", "nettime_ca", map[string]any{"error": err.Error()}
	}
	cl := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, Time: s.now, MinVersion: tls.VersionTLS12}}}
	resp, err := cl.Head(s.lab.NettimeURL)
	if err != nil {
		return "stop", "cannot_check", map[string]any{"error": err.Error()}
	}
	resp.Body.Close()
	d, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		return "stop", "cannot_check", map[string]any{"error": "no Date header"}
	}
	diff := s.now().Sub(d)
	data := map[string]any{"program": buildinfo.TS(s.now()), "internet": buildinfo.TS(d.In(buildinfo.IST())), "diff_s": int(diff.Seconds())}
	if diff > 5*time.Minute || diff < -5*time.Minute {
		return "stop", "clock_wrong", data
	}
	return "ok", "", data
}

func portOpen(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (s *standin) prepareNAS(ctx context.Context, unc string) (string, string, map[string]any, bool) {
	addr := net.JoinHostPort(s.cfg.NASIP, "445")
	data := map[string]any{}
	woken := false
	if !portOpen(addr) {
		if !s.cfg.Wake {
			return "fail", "nas_off_wake_disabled", data, false
		}
		mac, err := wake.ParseMAC(s.cfg.NASMAC)
		if err != nil {
			return "fail", "bad_mac", data, false
		}
		for i := 0; i < 3; i++ {
			_ = wake.Send(s.lab.WakeAddr, mac)
			time.Sleep(time.Second)
		}
		data["wake_sent"] = s.lab.WakeAddr
		start := time.Now()
		wait := time.Duration(s.cfg.WakeWaitS) * time.Second
		if wait == 0 {
			wait = 15 * time.Minute
		}
		for !portOpen(addr) {
			if time.Since(start) > wait {
				data["waited_s"] = int(time.Since(start).Seconds())
				return "fail", "nas_no_wake", data, false
			}
			select {
			case <-ctx.Done():
				return "stop", "service_stopping", data, false
			case <-time.After(5 * time.Second):
			}
		}
		data["port_open_after_s"] = int(time.Since(start).Seconds())
		woken = true
	}
	var sec secrets
	if b, err := os.ReadFile(s.cfg.Secrets); err == nil {
		_ = json.Unmarshal(b, &sec)
	}
	// The stand-in logs in with rclone's own SMB client (no Windows SMB session, so no error 1312 for
	// LocalSystem); the password goes to rclone obscured, in its environment, never on a command line.
	obs, err := s.obscure(sec.NASPassword)
	if err != nil {
		data["login"] = "rclone obscure: " + err.Error()
		return "fail", "nas_login", data, woken
	}
	s.smbEnv = []string{"RCLONE_SMB_HOST=" + s.cfg.NASIP, "RCLONE_SMB_USER=" + s.cfg.NASUser, "RCLONE_SMB_PASS=" + obs}
	var out []byte
	for try := 0; try < 3; try++ { // the stand-in's only retry: a share that has just come up
		c := exec.CommandContext(ctx, s.cfg.Rclone, "lsf", ":smb:"+s.cfg.NASShare, "--max-depth", "1", "--config", filepath.Join(s.lab.Home, "rclone.conf"))
		c.Env = append(os.Environ(), s.smbEnv...)
		if out, err = c.CombinedOutput(); err == nil {
			break
		}
		time.Sleep(3 * time.Second)
	}
	if err != nil {
		l := strings.TrimSpace(string(out))
		if len(l) > 300 {
			l = l[len(l)-300:]
		}
		data["login"] = l
		return "fail", "nas_login", data, woken
	}
	data["login"] = "ok (rclone smb)"
	return "ok", "", data, woken
}

func (s *standin) obscure(pw string) (string, error) {
	c := exec.Command(s.cfg.Rclone, "obscure", "-")
	c.Stdin = strings.NewReader(pw)
	b, err := c.Output()
	return strings.TrimSpace(string(b)), err
}

func (s *standin) rclone(ctx context.Context, dest, versions string) (int, string, error) {
	args := []string{"sync", s.cfg.Source, dest, "--exclude", "~$*", "--exclude", "~WRL*.tmp", "--exclude", "Thumbs.db",
		"--exclude", "desktop.ini", "--exclude", "_aamsim_root.json", "--retries", "1", "--low-level-retries", "2",
		"--config", filepath.Join(s.lab.Home, "rclone.conf"), "--log-file", filepath.Join(s.lab.Home, "rclone.log"), "-v"}
	if versions != "" {
		args = append(args, "--backup-dir", versions)
	}
	cmd := exec.CommandContext(ctx, s.cfg.Rclone, args...)
	cmd.Env = append(os.Environ(), s.smbEnv...)
	err := cmd.Run()
	line := s.cfg.Rclone + " " + strings.Join(args, " ")
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), line, nil
	}
	if err != nil {
		return -1, line, err
	}
	return 0, line, nil
}

func (s *standin) mail(subject, body string) error {
	if s.cfg.MailAddr == "" {
		return nil
	}
	var sec secrets
	b, err := os.ReadFile(s.cfg.Secrets)
	if err != nil {
		return err
	}
	_ = json.Unmarshal(b, &sec)
	pool, err := labca.PoolFromFile(s.lab.MailCA)
	if err != nil {
		return err
	}
	return mailsink.Send(s.cfg.MailAddr, pool, s.now, sec.MailUser, sec.MailPassword, "aam-lab-standin@lab.local", s.cfg.MailTo, subject, body)
}
