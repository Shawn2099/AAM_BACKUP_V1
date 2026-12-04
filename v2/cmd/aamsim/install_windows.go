//go:build sim && windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"aam/internal/sim/labinstall"
	"aam/internal/sim/ledger"
)

// installProduct installs the real lab build of the product (aam.exe built with -tags testseams) by its
// production commands under the lane's lab file (internal/sim/labinstall). The Windows objects it makes
// (Event Log source, dashboard firewall rule, service, watchdog task) go into the cleanup ledger under their
// exact lab names before `aam install` runs, so a harness crash at any point leaves nothing the cleanup
// does not know about.
func (c *controller) installProduct() error {
	p := c.plan
	exe := labinstall.Exe(p)
	if c.aam != "" {
		if err := copyFile(c.aam, exe); err != nil {
			return fmt.Errorf("lab build: %w", err)
		}
	}
	if _, err := os.Stat(exe); err != nil {
		return fmt.Errorf("lab build: %s is missing: pass --aam <aam.exe built with -tags testseams>", exe)
	}
	rc := filepath.Join(p.Bin, "rclone.exe")
	if _, err := os.Stat(rc); err != nil {
		if c.rclone == "" {
			return errors.New("lab build: --rclone <rclone.exe 1.76.0> is needed")
		}
		if err := copyFile(c.rclone, rc); err != nil {
			return err
		}
	}
	// The shutdown stand-in named by the lab file (shutdown_exe).
	self, _ := os.Executable()
	if err := copyFile(filepath.Join(filepath.Dir(self), "aamsim-nasoff.exe"), filepath.Join(p.Bin, "aamsim-nasoff.exe")); err != nil {
		return fmt.Errorf("shutdown stand-in: %w", err)
	}

	_, cerr := os.Stat(filepath.Join(p.Home, "config.toml"))
	fresh := os.IsNotExist(cerr)
	in := labinstall.Inputs{
		Plan: p, Scenario: c.sc, Exe: exe,
		MailUser: c.env.Secrets.MailUser, MailPassword: c.env.Secrets.MailPassword,
		NASPassword: c.env.Secrets.NASPassword, AdminPassword: c.env.Secrets.DashboardPass,
		Alerts: []string{"office@lab.local", "partner@lab.local"},
	}
	objs := []struct{ kind, name string }{ // undone newest first: task, service, rule, source
		{ledger.KindLabEventSource, p.ServiceName},
		{ledger.KindLabFirewall, ledger.LabFirewallRule(p.ServiceName)},
		{ledger.KindLabService, p.ServiceName},
		{ledger.KindLabTask, p.TaskName},
	}
	var seqs []int64
	err := labinstall.Install(runProduct, in, fresh, labinstall.Hooks{
		Log: c.logf,
		BeforeInstall: func() error {
			for _, o := range objs {
				s, err := c.led.Intent(o.kind, o.name, map[string]string{"exe": exe})
				if err != nil {
					return err
				}
				seqs = append(seqs, s)
			}
			return nil
		},
		AfterInstall: func(err error) {
			// On failure the intents stay outstanding: some objects may exist, and cleanup removes them.
			if err == nil {
				for _, s := range seqs {
					_ = c.led.Mark(s, ledger.Done, "aam install")
				}
			}
		},
	})
	if err != nil {
		return err
	}
	c.productInstalled = true
	if err := c.lapseWatchdogTask(); err != nil {
		return err
	}
	how := "installed"
	if !fresh {
		how = "reinstalled (existing lab home)"
	}
	c.env.Note("server", fmt.Sprintf("LAB BUILD of the product %s as service %s, watchdog task %s", how, p.ServiceName, p.TaskName))
	return nil
}

// runProduct runs one product command and waits at most 10 minutes for it.
func runProduct(cmd labinstall.Cmd) (labinstall.Result, error) {
	x := exec.Command(cmd.Exe, cmd.Args...)
	x.Env = append(os.Environ(), cmd.Env...)
	if cmd.Stdin != nil {
		x.Stdin = bytes.NewReader(cmd.Stdin)
	}
	var out bytes.Buffer
	x.Stdout, x.Stderr = &out, &out
	if err := x.Start(); err != nil {
		return labinstall.Result{}, err
	}
	done := make(chan error, 1)
	go func() { done <- x.Wait() }()
	select {
	case err := <-done:
		var ee *exec.ExitError
		if err != nil && !errors.As(err, &ee) {
			return labinstall.Result{Output: out.String()}, err
		}
		return labinstall.Result{Exit: x.ProcessState.ExitCode(), Output: out.String()}, nil
	case <-time.After(10 * time.Minute):
		_ = x.Process.Kill()
		<-done
		return labinstall.Result{Exit: -1, Output: out.String()}, fmt.Errorf("%s: no exit within 10 minutes", cmd.Step)
	}
}
