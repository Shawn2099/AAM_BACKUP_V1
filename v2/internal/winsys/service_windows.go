//go:build windows

package winsys

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

type svcHandler struct {
	fn func(args []string, r <-chan ChangeRequest, s chan<- Status) (bool, uint32)
}

func (h *svcHandler) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	cr := make(chan ChangeRequest, 8)
	st := make(chan Status, 8)

	go func() {
		for req := range r {
			var cmd Cmd
			switch req.Cmd {
			case svc.Stop:
				cmd = CmdStop
			case svc.Shutdown:
				cmd = CmdShutdown
			case svc.PreShutdown:
				cmd = CmdPreshutdown
			default:
				cmd = CmdInterrogate
			}
			cr <- ChangeRequest{Cmd: cmd}
		}
		close(cr)
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for s := range st {
			// A Stopped status is not forwarded. svc.Status has no exit-code fields, so x/sys would report
			// SERVICE_STOPPED with exit code 0 at once, and the SCM would see a clean stop: its recovery
			// actions (restart after a non-zero exit: dashboard Restart code 9, panic code 8) would never run. x/sys
			// reports the final SERVICE_STOPPED itself, with the (svcSpecific, code) this Execute returns.
			if s.State == StateStopped {
				continue
			}
			changes <- toSvcStatus(s)
		}
	}()

	svcSpecific, code := h.fn(args, cr, st)
	close(st)
	<-done
	return svcSpecific, code
}

func toSvcStatus(s Status) svc.Status {
	var state svc.State
	switch s.State {
	case StateStopped:
		state = svc.Stopped
	case StateStartPending:
		state = svc.StartPending
	case StateStopPending:
		state = svc.StopPending
	case StateRunning:
		state = svc.Running
	case StatePaused:
		state = svc.Paused
	}
	var acc svc.Accepted
	if s.Accepts&AcceptStop != 0 {
		acc |= svc.AcceptStop
	}
	if s.Accepts&AcceptShutdown != 0 {
		acc |= svc.AcceptShutdown
	}
	if s.Accepts&AcceptPreshutdown != 0 {
		acc |= svc.AcceptPreShutdown
	}
	return svc.Status{
		State:      state,
		Accepts:    acc,
		CheckPoint: s.CheckPoint,
		WaitHint:   s.WaitHint,
	}
}

// RunService runs the process under the Windows SCM.
func RunService(name string, handler func(args []string, r <-chan ChangeRequest, s chan<- Status) (svcSpecific bool, code uint32)) error {
	return svc.Run(name, &svcHandler{fn: handler})
}

// IsWindowsService reports whether the current process is running as a Windows service.
func IsWindowsService() (bool, error) {
	return svc.IsWindowsService()
}

// InstallService installs or reconfigures a Windows service idempotently.
func InstallService(sp InstallSpec) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(sp.Name)
	if err == nil {
		_ = s.Close()
		return ConfigureService(sp)
	}

	cfg := mgr.Config{
		ServiceType:      0x10, // SERVICE_WIN32_OWN_PROCESS
		StartType:        mgr.StartAutomatic,
		ErrorControl:     mgr.ErrorNormal,
		DisplayName:      sp.DisplayName,
		Description:      sp.Description,
		ServiceStartName: sp.Account,
		Password:         sp.Password,
		DelayedAutoStart: sp.Delayed,
	}
	s, err = m.CreateService(sp.Name, sp.BinaryPath, cfg, sp.Args...)
	if err != nil {
		return err
	}
	_ = s.Close()
	return nil
}

// ConfigureService updates an existing service's configuration.
func ConfigureService(sp InstallSpec) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(sp.Name)
	if err != nil {
		if isMissingSvcErr(err) {
			return ErrNotInstalled
		}
		return err
	}
	defer func() { _ = s.Close() }()

	cur, err := s.Config()
	if err != nil {
		return err
	}
	cur.BinaryPathName = BinaryPathName(sp.BinaryPath, sp.Args)
	if sp.DisplayName != "" {
		cur.DisplayName = sp.DisplayName
	}
	if sp.Description != "" {
		cur.Description = sp.Description
	}
	if sp.Account != "" {
		cur.ServiceStartName = sp.Account
	}
	if sp.Password != "" {
		cur.Password = sp.Password
	}
	cur.StartType = mgr.StartAutomatic
	cur.DelayedAutoStart = sp.Delayed
	return s.UpdateConfig(cur)
}

// SetRecovery configures SCM failure recovery actions.
func SetRecovery(name string, actions []RecoveryAction, reset time.Duration, onNonCrash bool) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(name)
	if err != nil {
		if isMissingSvcErr(err) {
			return ErrNotInstalled
		}
		return err
	}
	defer func() { _ = s.Close() }()

	ra := make([]mgr.RecoveryAction, len(actions))
	for i, a := range actions {
		t := mgr.NoAction
		if a.Type == "restart" {
			t = mgr.ServiceRestart
		}
		ra[i] = mgr.RecoveryAction{Type: t, Delay: a.Delay}
	}
	if err := s.SetRecoveryActions(ra, uint32(reset.Seconds())); err != nil {
		return err
	}
	return s.SetRecoveryActionsOnNonCrashFailures(onNonCrash)
}

// StartService starts an installed Windows service. ERROR_SERVICE_ALREADY_RUNNING (1056) comes back as
// ErrAlreadyRunning: the service is running, which is usually what the caller wants (an SCM recovery restart
// can win the race against a manual start), but only the caller knows whether it may claim the start. Setup
// treats it as success (setup.RealWin); the watchdog logs "already running". Callers that must know the
// running process is a fresh one (upgrade, rollback) check the state themselves; see setup.startFresh.
func StartService(name string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(name)
	if err != nil {
		if isMissingSvcErr(err) {
			return ErrNotInstalled
		}
		return err
	}
	defer func() { _ = s.Close() }()
	if err := s.Start(); err != nil {
		if isAlreadyRunningErr(err) {
			return ErrAlreadyRunning
		}
		return err
	}
	return nil
}

// isAlreadyRunningErr reports ERROR_SERVICE_ALREADY_RUNNING (1056).
func isAlreadyRunningErr(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && errno == 1056
}

// StopService sends Stop to a Windows service and waits up to wait for Stopped.
func StopService(name string, wait time.Duration) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(name)
	if err != nil {
		if isMissingSvcErr(err) {
			return ErrNotInstalled
		}
		return err
	}
	defer func() { _ = s.Close() }()

	// Already stopped is success, and a stop already pending is only waited for (R4-2): sending Stop to
	// such a service fails with ERROR_SERVICE_NOT_ACTIVE (1062), which would block upgrade and rollback
	// exactly when a crashed service needs the fixed build.
	st, err := s.Query()
	if err != nil {
		return err
	}
	if st.State != svc.Stopped && st.State != svc.StopPending {
		st, err = s.Control(svc.Stop)
		if err != nil {
			if !isNotActiveErr(err) {
				return err
			}
			st, err = s.Query()
			if err != nil {
				return err
			}
		}
	}
	deadline := time.Now().Add(wait)
	for st.State != svc.Stopped {
		if time.Now().After(deadline) {
			return errors.New("winsys: service stop timed out")
		}
		time.Sleep(250 * time.Millisecond)
		st, err = s.Query()
		if err != nil {
			return err
		}
	}
	return nil
}

// isNotActiveErr reports ERROR_SERVICE_NOT_ACTIVE (1062): the service is not running.
func isNotActiveErr(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && errno == 1062
}

// DeleteService removes a Windows service (returns nil if not installed).
func DeleteService(name string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(name)
	if err != nil {
		if isMissingSvcErr(err) {
			return nil
		}
		return err
	}
	defer func() { _ = s.Close() }()
	return s.Delete()
}

// QueryService returns live service status; missing service returns StateNotInstalled, nil.
func QueryService(name string) (ServiceInfo, error) {
	m, err := mgr.Connect()
	if err != nil {
		return ServiceInfo{}, err
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(name)
	if err != nil {
		if isMissingSvcErr(err) {
			return ServiceInfo{State: StateNotInstalled}, nil
		}
		return ServiceInfo{}, err
	}
	defer func() { _ = s.Close() }()

	st, err := s.Query()
	if err != nil {
		return ServiceInfo{}, err
	}
	cfg, _ := s.Config()
	return ServiceInfo{
		State:     mapSvcState(st.State),
		StartType: mapStartType(cfg.StartType),
		Delayed:   cfg.DelayedAutoStart,
		Pid:       st.ProcessId,
	}, nil
}

// QueryServiceConfig returns service configuration or ErrNotInstalled.
func QueryServiceConfig(name string) (ServiceConfig, error) {
	m, err := mgr.Connect()
	if err != nil {
		return ServiceConfig{}, err
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(name)
	if err != nil {
		if isMissingSvcErr(err) {
			return ServiceConfig{}, ErrNotInstalled
		}
		return ServiceConfig{}, err
	}
	defer func() { _ = s.Close() }()

	cfg, err := s.Config()
	if err != nil {
		return ServiceConfig{}, err
	}
	sc := ServiceConfig{
		Account:     cfg.ServiceStartName,
		StartType:   mapStartType(cfg.StartType),
		Delayed:     cfg.DelayedAutoStart,
		BinaryPath:  cfg.BinaryPathName,
		DisplayName: cfg.DisplayName,
		Description: cfg.Description,
	}
	if ras, rerr := s.RecoveryActions(); rerr == nil {
		for _, r := range ras {
			t := "none"
			if r.Type == mgr.ServiceRestart {
				t = "restart"
			}
			sc.Recovery = append(sc.Recovery, RecoveryAction{Type: t, Delay: r.Delay})
		}
	}
	if rp, rerr := s.ResetPeriod(); rerr == nil {
		sc.FailureResetPeriod = time.Duration(rp) * time.Second
	}
	if onNC, rerr := s.RecoveryActionsOnNonCrashFailures(); rerr == nil {
		sc.FailureActionsOnNonCrash = onNC
	}
	return sc, nil
}

func mapSvcState(st svc.State) State {
	switch st {
	case svc.Stopped:
		return StateStopped
	case svc.StartPending:
		return StateStartPending
	case svc.StopPending:
		return StateStopPending
	case svc.Running:
		return StateRunning
	case svc.Paused:
		return StatePaused
	default:
		return StateStopped
	}
}

func mapStartType(st uint32) string {
	switch st {
	case mgr.StartAutomatic:
		return "automatic"
	case mgr.StartManual:
		return "manual"
	case mgr.StartDisabled:
		return "disabled"
	default:
		return "manual"
	}
}

func isMissingSvcErr(err error) bool {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == 1060 // ERROR_SERVICE_DOES_NOT_EXIST
	}
	return strings.Contains(strings.ToLower(err.Error()), "does not exist")
}

// SetServiceEnvironment sets the service's own environment (the REG_MULTI_SZ value Environment under its
// service key), entries "NAME=value". The service manager adds them to the process environment at start.
func SetServiceEnvironment(name string, env []string) error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+name, registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return ErrNotInstalled
		}
		return fmt.Errorf("winsys: open service key %s: %w", name, err)
	}
	defer func() { _ = k.Close() }()
	if err := k.SetStringsValue("Environment", env); err != nil {
		return fmt.Errorf("winsys: set service environment %s: %w", name, err)
	}
	return nil
}
