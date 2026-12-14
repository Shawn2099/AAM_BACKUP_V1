//go:build sim && windows

package win

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func labName(n string) error {
	if !strings.HasPrefix(strings.ToLower(n), "aam_sim_") {
		return fmt.Errorf("refused: %q is not an aam_sim_ name", n)
	}
	return nil
}

func testNet(ip string) error {
	a := net.ParseIP(ip)
	_, tn, _ := net.ParseCIDR("192.0.2.0/24")
	if a == nil || !tn.Contains(a) {
		return fmt.Errorf("refused: %q is not a TEST-NET-1 stand-in address", ip)
	}
	return nil
}

// psEnv runs a PowerShell script with extra environment variables (passwords never go on the command line).
func psEnv(timeout time.Duration, env map[string]string, script string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, Tool("powershell.exe"), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-Command", "$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; try { "+script+" } catch { Write-Output $_; exit 1 }; exit 0")
	cmd.Env = os.Environ()
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if err != nil {
		return out.String(), fmt.Errorf("powershell: %v: %s", err, lastLines(out.String(), 4))
	}
	return strings.TrimSpace(out.String()), nil
}

// ---------- the stand-in NAS address ----------

const loopbackIdx = "(Get-NetIPInterface -AddressFamily IPv4 | Where-Object { $_.InterfaceAlias -like 'Loopback Pseudo-Interface*' } | Select-Object -First 1).InterfaceIndex"

// AddLoopbackIP adds ip/32 to the loopback pseudo-interface, in the active store only (gone after a
// restart; no persistent network setting changes; no real network card is touched). SkipAsSource keeps
// Windows from using it as a source address.
func AddLoopbackIP(ip string) error {
	if err := testNet(ip); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf(
		"if (-not (Get-NetIPAddress -IPAddress %s -ErrorAction SilentlyContinue)) { New-NetIPAddress -InterfaceIndex (%s) -IPAddress %s -PrefixLength 32 -PolicyStore ActiveStore -SkipAsSource $true | Out-Null }",
		Q(ip), loopbackIdx, Q(ip)))
	return err
}

// RemoveIP removes a stand-in address (only TEST-NET-1); absent is fine.
func RemoveIP(ip string) error {
	if err := testNet(ip); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf("Get-NetIPAddress -IPAddress %s -ErrorAction SilentlyContinue | Remove-NetIPAddress -Confirm:$false", Q(ip)))
	return err
}

// HasIP reports whether the address exists.
func HasIP(ip string) bool {
	out, err := PS(30*time.Second, fmt.Sprintf("@(Get-NetIPAddress -IPAddress %s -ErrorAction SilentlyContinue).Count", Q(ip)))
	return err == nil && strings.TrimSpace(out) != "0"
}

// PortOpen probes a TCP port.
func PortOpen(addr string, timeout time.Duration) bool {
	c, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// ---------- firewall ----------

// BlockRemote adds an outbound block rule for TCP to ip:port.
func BlockRemote(name, ip string, port int) error {
	if err := labName(name); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf(
		"Remove-NetFirewallRule -Name %s -ErrorAction SilentlyContinue; New-NetFirewallRule -Name %s -DisplayName %s -Direction Outbound -Action Block -Protocol TCP -RemoteAddress %s -RemotePort %d | Out-Null",
		Q(name), Q(name), Q(name), Q(ip), port))
	return err
}

// BlockProgram adds an outbound block rule for one program path (internet down for the lab programs).
func BlockProgram(name, program string) error {
	if err := labName(name); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf(
		"Remove-NetFirewallRule -Name %s -ErrorAction SilentlyContinue; New-NetFirewallRule -Name %s -DisplayName %s -Direction Outbound -Action Block -Program %s | Out-Null",
		Q(name), Q(name), Q(name), Q(program)))
	return err
}

// RemoveRule removes a firewall rule by name; absent is fine.
func RemoveRule(name string) error {
	if err := labName(name); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf("Remove-NetFirewallRule -Name %s -ErrorAction SilentlyContinue", Q(name)))
	return err
}

// ---------- local users ----------

// CreateUser makes a local user (or resets its password if it exists).
func CreateUser(name, password string) error {
	if err := labName(name); err != nil {
		return err
	}
	_, err := psEnv(60*time.Second, map[string]string{"AAMSIM_PW": password}, fmt.Sprintf(
		"$p = ConvertTo-SecureString $env:AAMSIM_PW -AsPlainText -Force; if (Get-LocalUser -Name %s -ErrorAction SilentlyContinue) { Set-LocalUser -Name %s -Password $p } else { New-LocalUser -Name %s -Password $p -PasswordNeverExpires -AccountNeverExpires -UserMayNotChangePassword -Description 'aamsim lab NAS stand-in user' | Out-Null }",
		Q(name), Q(name), Q(name)))
	return err
}

// SetPassword changes a lab user's password.
func SetPassword(name, password string) error {
	if err := labName(name); err != nil {
		return err
	}
	_, err := psEnv(60*time.Second, map[string]string{"AAMSIM_PW": password}, fmt.Sprintf(
		"Set-LocalUser -Name %s -Password (ConvertTo-SecureString $env:AAMSIM_PW -AsPlainText -Force)", Q(name)))
	return err
}

// DeleteUser removes a lab user; absent is fine.
func DeleteUser(name string) error {
	if err := labName(name); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf("Remove-LocalUser -Name %s -ErrorAction SilentlyContinue", Q(name)))
	return err
}

// ---------- shares ----------

// CreateShare shares path as name with full access for user (and the NTFS modify right on the folder).
func CreateShare(name, path, user string) error {
	if err := labName(name); err != nil {
		return err
	}
	if _, err := Run(60*time.Second, "icacls.exe", path, "/grant", user+":(OI)(CI)M"); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf(
		"if (-not (Get-SmbShare -Name %s -ErrorAction SilentlyContinue)) { New-SmbShare -Name %s -Path %s -FullAccess %s -Description 'aamsim NAS stand-in' | Out-Null }",
		Q(name), Q(name), Q(path), Q(user)))
	return err
}

// RemoveShare removes a lab share (closing its sessions); absent is fine.
func RemoveShare(name string) error {
	if err := labName(name); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf("if (Get-SmbShare -Name %s -ErrorAction SilentlyContinue) { Remove-SmbShare -Name %s -Force }", Q(name), Q(name)))
	return err
}

// HasShare reports whether the share exists.
func HasShare(name string) bool {
	out, err := PS(30*time.Second, fmt.Sprintf("@(Get-SmbShare -Name %s -ErrorAction SilentlyContinue).Count", Q(name)))
	return err == nil && strings.TrimSpace(out) != "0"
}

// ---------- ACLs ----------

// Deny adds a deny ACE for sid (a SID string "*S-1-1-0" or an account name) with the given rights.
func Deny(path, who, rights string) error {
	_, err := Run(60*time.Second, "icacls.exe", path, "/deny", who+":"+rights)
	return err
}

// RemoveDeny removes every deny ACE of who on path.
func RemoveDeny(path, who string) error {
	_, err := Run(60*time.Second, "icacls.exe", path, "/remove:d", who)
	return err
}

// RestrictToAdmins makes a folder readable only by Administrators and SYSTEM (lab keys and passwords).
func RestrictToAdmins(path string) error {
	_, err := Run(60*time.Second, "icacls.exe", path, "/inheritance:r", "/grant:r", "*S-1-5-32-544:(OI)(CI)F", "/grant:r", "*S-1-5-18:(OI)(CI)F")
	return err
}

// ---------- scheduled tasks (SMB steps as SYSTEM) ----------

// RunAsSystem runs cmdline as SYSTEM through a temporary task, waits for it, returns its output and
// removes the task. The command goes into a .cmd file in dir (no delayed expansion, so "!" in a password
// stays as it is); its output and exit code go beside it.
func RunAsSystem(name, dir, cmdline string, timeout time.Duration) (string, error) {
	if err := labName(name); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	script := filepath.Join(dir, name+".cmd")
	out := filepath.Join(dir, name+".out.txt")
	done := filepath.Join(dir, name+".done")
	_ = os.Remove(done)
	_ = os.Remove(out)
	body := "@echo off\r\n" + cmdline + ` > "` + out + `" 2>&1` + "\r\n" + `echo %errorlevel% > "` + done + `"` + "\r\n"
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		return "", err
	}
	defer os.Remove(script)
	_, err := PS(60*time.Second, fmt.Sprintf(
		"$a = New-ScheduledTaskAction -Execute 'cmd.exe' -Argument %s; Register-ScheduledTask -TaskName %s -Action $a -User 'SYSTEM' -RunLevel Highest -Force | Out-Null; Start-ScheduledTask -TaskName %s",
		Q(`/c "`+script+`"`), Q(name), Q(name)))
	defer func() { _ = DeleteTask(name) }()
	if err != nil {
		return "", err
	}
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		if b, err := os.ReadFile(done); err == nil && len(bytes.TrimSpace(b)) > 0 {
			o, _ := os.ReadFile(out)
			code := strings.TrimSpace(string(b))
			if code != "0" {
				return string(o), fmt.Errorf("task %s: exit %s: %s", name, code, lastLines(string(o), 3))
			}
			return string(o), nil
		}
	}
	return "", fmt.Errorf("task %s did not finish within %v", name, timeout)
}

// DeleteTask removes a lab task; absent is fine.
func DeleteTask(name string) error {
	if err := labName(name); err != nil {
		return err
	}
	_, err := PS(60*time.Second, fmt.Sprintf("Unregister-ScheduledTask -TaskName %s -Confirm:$false -ErrorAction SilentlyContinue", Q(name)))
	return err
}

// ---------- VSS ----------

var guidRe = regexp.MustCompile(`\{[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}\}`)

// CreateShadow makes a client-accessible shadow copy of volume ("E:\") and returns its ID.
func CreateShadow(volume string) (string, error) {
	out, err := PS(5*time.Minute, fmt.Sprintf("$r = (Get-WmiObject -List Win32_ShadowCopy).Create(%s, 'ClientAccessible'); if ($r.ReturnValue -ne 0) { throw ('Win32_ShadowCopy.Create returned ' + $r.ReturnValue) }; $r.ShadowID", Q(volume)))
	if err != nil {
		return "", err
	}
	id := guidRe.FindString(out)
	if id == "" {
		return "", fmt.Errorf("no shadow ID in %q", out)
	}
	return strings.ToUpper(id), nil
}

// DeleteShadow deletes one shadow copy by the ID the harness recorded.
func DeleteShadow(id string) error {
	if !guidRe.MatchString(id) || guidRe.FindString(id) != id {
		return fmt.Errorf("refused: %q is not one shadow ID", id)
	}
	r, err := Run(5*time.Minute, "vssadmin.exe", "delete", "shadows", "/shadow="+id, "/quiet")
	if err != nil && strings.Contains(strings.ToLower(r.Out), "no items found") {
		return nil
	}
	return err
}

// ShadowIDs lists every shadow copy ID on the machine (read only).
func ShadowIDs() ([]string, error) {
	r, err := Run(2*time.Minute, "vssadmin.exe", "list", "shadows")
	if err != nil && !strings.Contains(strings.ToLower(r.Out), "no items found") {
		return nil, err
	}
	var ids []string
	for _, ln := range strings.Split(r.Out, "\n") {
		if strings.Contains(ln, "Shadow Copy ID") {
			if id := guidRe.FindString(ln); id != "" {
				ids = append(ids, strings.ToUpper(id))
			}
		}
	}
	return ids, nil
}

// VSSStartType returns the start type of the VSS service ("demand", "disabled", ...).
func VSSStartType() (string, error) {
	r, err := Run(30*time.Second, "sc.exe", "qc", "VSS")
	if err != nil {
		return "", err
	}
	for _, ln := range strings.Split(r.Out, "\n") {
		if strings.Contains(ln, "START_TYPE") {
			f := strings.Fields(ln)
			if len(f) > 0 {
				switch strings.ToUpper(f[len(f)-1]) {
				case "DEMAND_START":
					return "demand", nil
				case "DISABLED":
					return "disabled", nil
				case "AUTO_START":
					return "auto", nil
				}
			}
		}
	}
	return "", fmt.Errorf("start type not found: %s", r.Out)
}

// SetVSSStartType sets the VSS service start type (the only non-lab service the harness touches, and only
// its start type; the old value is in the ledger and is restored).
func SetVSSStartType(t string) error {
	switch t {
	case "demand", "disabled", "auto":
	default:
		return fmt.Errorf("start type %q", t)
	}
	_, err := Run(30*time.Second, "sc.exe", "config", "VSS", "start=", t)
	return err
}

// StopVSS stops the VSS service and waits until it is stopped. A disabled start type alone does not stop a
// VSS service that is already running (it idles out by itself only after some minutes), and a running VSS
// still makes snapshots (F6, docs/reviews/2026-12-04_L20_stage1_triage.md). Already stopped is fine.
func StopVSS(timeout time.Duration) error {
	if st, _, err := ServiceState("VSS"); err == nil && st == "stopped" {
		return nil
	}
	_, stopErr := Run(30*time.Second, "sc.exe", "stop", "VSS")
	for end := time.Now().Add(timeout); ; time.Sleep(time.Second) {
		st, _, err := ServiceState("VSS")
		if err == nil && st == "stopped" {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("VSS service still %q after %v (stop: %v, query: %v)", st, timeout, stopErr, err)
		}
	}
}

// ResizeShadowStorage caps shadow storage for a lab volume on itself.
func ResizeShadowStorage(volume string, mb int) error {
	_, err := Run(2*time.Minute, "vssadmin.exe", "add", "shadowstorage", "/for="+volume, "/on="+volume, fmt.Sprintf("/maxsize=%dMB", mb))
	if err != nil {
		_, err = Run(2*time.Minute, "vssadmin.exe", "resize", "shadowstorage", "/for="+volume, "/on="+volume, fmt.Sprintf("/maxsize=%dMB", mb))
	}
	return err
}

// DeleteShadowStorage removes the association of a lab volume.
func DeleteShadowStorage(volume string) error {
	_, err := Run(2*time.Minute, "vssadmin.exe", "delete", "shadowstorage", "/for="+volume, "/on="+volume, "/quiet")
	return err
}

// ---------- virtual disks ----------

func diskpart(dir, script string) (string, error) {
	f := filepath.Join(dir, fmt.Sprintf("diskpart_%d.txt", time.Now().UnixNano()))
	if err := os.WriteFile(f, []byte(script), 0o644); err != nil {
		return "", err
	}
	defer os.Remove(f)
	r, err := Run(10*time.Minute, "diskpart.exe", "/s", f)
	return r.Out, err
}

// CreateVHD makes an expandable virtual disk of mb, formats it NTFS and mounts it at mount (an empty
// folder). No drive letter is used.
func CreateVHD(path string, mb int, mount string) error {
	if err := os.MkdirAll(mount, 0o755); err != nil {
		return err
	}
	_, err := diskpart(filepath.Dir(path), fmt.Sprintf("create vdisk file=\"%s\" maximum=%d type=expandable\nselect vdisk file=\"%s\"\nattach vdisk\ncreate partition primary\nformat fs=ntfs quick label=aamsim\nassign mount=\"%s\"\n", path, mb, path, mount))
	return err
}

// DetachVHD detaches a lab virtual disk (the file is removed by cleanup --purge with the lane folders).
func DetachVHD(path string) error {
	out, err := diskpart(filepath.Dir(path), fmt.Sprintf("select vdisk file=\"%s\"\ndetach vdisk\n", path))
	if err != nil && (strings.Contains(out, "not attached") || strings.Contains(out, "is not attached")) {
		return nil
	}
	return err
}

// MountVolume returns the volume GUID path mounted at a folder (for vssadmin /for=).
func MountVolume(mount string) (string, error) {
	r, err := Run(30*time.Second, "mountvol.exe", strings.TrimRight(mount, `\`)+`\`, "/L")
	return strings.TrimSpace(r.Out), err
}

// AttachVHD attaches an existing lab virtual disk (its mount folder comes back with it).
func AttachVHD(path string) error {
	out, err := diskpart(filepath.Dir(path), fmt.Sprintf("select vdisk file=\"%s\"\nattach vdisk\n", path))
	if err != nil && strings.Contains(strings.ToLower(out), "already attached") {
		return nil
	}
	return err
}
