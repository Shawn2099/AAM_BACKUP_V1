// Package winsys wraps Windows OS APIs (Job Objects, SCM, DPAPI, WNet, Event Log).
package winsys

import (
	"errors"
	"os"
	"time"
)

const (
	// ServiceName is the Windows service name (03 s9).
	ServiceName = "AamBackup"
	// ServiceAccount is the account the service runs as: Local System (P52, P82). SCM reports it as "LocalSystem".
	ServiceAccount = "LocalSystem"
	// LegacyServiceAccount is the dedicated account older installs created. Nothing creates it now; uninstall
	// removes it if it is still there.
	LegacyServiceAccount = `.\AamBackupSvc`
	// EventSource is the Windows Application Event Log source (03 s9).
	EventSource = "AamBackup"
	// TaskName is the scheduled watchdog task name (03 s9).
	TaskName = `\AAM\Watchdog`
	// FirewallRule is the dashboard inbound firewall rule name (03 s9).
	FirewallRule = "AAM Backup Dashboard"
)

var (
	// ErrDPAPI wraps Win32 DPAPI errors.
	ErrDPAPI = errors.New("winsys: DPAPI error")
	// ErrNotInstalled is returned when querying/configuring/starting/stopping a missing service.
	ErrNotInstalled = errors.New("winsys: service not installed")
	// ErrRightNotAllowed is returned for privileges/rights outside the allow-list.
	ErrRightNotAllowed = errors.New("winsys: privilege or right not allowed")
	// ErrNotFound is returned by SendARP when the address is not on this subnet or does not answer.
	ErrNotFound = errors.New("winsys: not found")
)

// Job represents a Windows Job Object (or process-kill fallback on non-Windows).
type Job interface {
	Assign(p *os.Process) error
	Close() error
}

// DPAPI adapts Protect/Unprotect to a struct value (e.g. secrets.Cipher).
type DPAPI struct{}

// Protect encrypts plain with machine-scope DPAPI.
func (DPAPI) Protect(plain []byte) ([]byte, error) { return Protect(plain) }

// Unprotect decrypts blob with machine-scope DPAPI.
func (DPAPI) Unprotect(blob []byte) ([]byte, error) { return Unprotect(blob) }

// Cmd represents a Windows SCM control command.
type Cmd int

const (
	CmdInterrogate Cmd = iota
	CmdStop
	CmdShutdown
)

// ChangeRequest is delivered on the service control channel.
type ChangeRequest struct {
	Cmd Cmd
}

// State represents the Windows service state.
type State int

const (
	StateStopped State = iota
	StateStartPending
	StateStopPending
	StateRunning
	StatePaused
	StateNotInstalled
)

// Accepts is a bitmask of SCM accepted controls.
type Accepts uint32

const (
	AcceptStop     Accepts = 1 << 0
	AcceptShutdown Accepts = 1 << 1
)

// Status is reported to the SCM via the status channel.
type Status struct {
	State           State
	Accepts         Accepts
	CheckPoint      uint32
	WaitHint        uint32
	ExitCode        uint32
	ServiceSpecific bool
}

// ServiceInfo describes the live state of a Windows service.
type ServiceInfo struct {
	State     State
	StartType string // "automatic" | "manual" | "disabled"
	Delayed   bool
	Pid       uint32
}

// RecoveryAction describes one SCM failure recovery action.
type RecoveryAction struct {
	Type  string // "restart" | "none"
	Delay time.Duration
}

// ServiceConfig describes the installed service configuration.
type ServiceConfig struct {
	Account                  string
	StartType                string
	Delayed                  bool
	BinaryPath               string
	DisplayName              string
	Description              string
	Recovery                 []RecoveryAction
	FailureResetPeriod       time.Duration
	FailureActionsOnNonCrash bool
}

// InstallSpec configures InstallService / ConfigureService.
type InstallSpec struct {
	Name        string
	DisplayName string
	Description string
	BinaryPath  string
	Args        []string
	Account     string
	Password    string
	Delayed     bool
}

// ToolResult holds the output of RunSystemTool / RunAs.
type ToolResult struct {
	Exit     int
	Stdout   string
	Stderr   string
	SpawnErr error
	TimedOut bool
}

// TaskSpec describes a Windows Scheduled Task for RegisterTask.
type TaskSpec struct {
	Name          string
	Exe           string
	Args          []string
	Every         time.Duration
	BootDelay     time.Duration
	TimeLimit     time.Duration
	StartBoundary time.Time
	TempDir       string
}

// TaskInfo describes an existing scheduled task.
type TaskInfo struct {
	Exists         bool
	Enabled        bool
	User           string
	RepeatEvery    time.Duration
	BootDelay      time.Duration
	MultiplePolicy string
	ExecPath       string
	Args           string
}

// FirewallRuleInfo describes an existing Windows Firewall rule.
type FirewallRuleInfo struct {
	Exists    bool
	Enabled   bool
	Protocol  string
	LocalPort string
	RemoteIP  string
	Direction string
	Action    string
	Program   string
}
