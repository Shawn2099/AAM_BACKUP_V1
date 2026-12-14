// Package winsys wraps Windows OS APIs (Job Objects, SCM, DPAPI, WNet, Event Log).
package winsys

import (
	"errors"
	"os"
	"time"
)

// ServiceAccount is the account the service runs as: Local System (P52, P82). SCM reports it as "LocalSystem".
const ServiceAccount = "LocalSystem"

// The Windows object names (03 s9). They are variables only so that a lab build (build tag testseams, a lab
// file named, internal/lab) can give every object a lab name at process start, before anything uses them
// (app.LabInit). Nothing else assigns them; a release build always has these values.
var (
	// ServiceName is the Windows service name (03 s9).
	ServiceName = "AamBackup"
	// LegacyServiceAccount is the dedicated account older installs created. Nothing creates it now, and AAM never
	// deletes a Windows account (P248): install and uninstall only report it when it exists. Empty in a lab.
	LegacyServiceAccount = `.\AamBackupSvc`
	// EventSource is the Windows Application Event Log source (03 s9).
	EventSource = "AamBackup"
	// TaskName is the scheduled watchdog task name (03 s9).
	TaskName = `\AAM\Watchdog`
	// FirewallRule is the dashboard inbound firewall rule name (03 s9).
	FirewallRule = "AAM Backup Dashboard"
)

// labTool is set by labtool_testseams.go. Nil in a release build. When set, runTool asks it, for every
// allow-listed tool, whether a lab stand-in replaces the tool (shutdown only) or the call is refused.
var labTool func(name string) (exe string, use bool, err error)

// labShutdownExe is the lab stand-in for shutdown.exe, set by SetLabShutdown. It is read only through labTool.
var labShutdownExe string

// SetLabShutdown names the lab stand-in started in place of shutdown.exe, with the same arguments. Only a lab
// build reads it (labTool); in a release build it has no effect.
func SetLabShutdown(exe string) { labShutdownExe = exe }

var (
	// ErrDPAPI wraps Win32 DPAPI errors.
	ErrDPAPI = errors.New("winsys: DPAPI error")
	// ErrNotInstalled is returned when querying/configuring/starting/stopping a missing service.
	ErrNotInstalled = errors.New("winsys: service not installed")
	// ErrAlreadyRunning: StartService found the service already running (ERROR_SERVICE_ALREADY_RUNNING, 1056).
	ErrAlreadyRunning = errors.New("winsys: service already running")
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
	// CmdPreshutdown is SERVICE_CONTROL_PRESHUTDOWN: sent before the shutdown control, with a long timeout
	// (180 s by default), so a stop can finish. P219, R4-14.
	CmdPreshutdown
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
	// AcceptPreshutdown is SERVICE_ACCEPT_PRESHUTDOWN (P219, R4-14).
	AcceptPreshutdown Accepts = 1 << 2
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
