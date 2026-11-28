# Go & Windows Server 2016+ Copy-Ready Implementation Recipes (`v2-lean`)

> **SUPERSEDED / HISTORY ONLY.** The authority is `GO_ARCHITECTURE_V3.md` (rev 3) plus `plan/` (`03_DATA_AND_FORMATS.md` for data and flags, `plan/02_MODULE_SPECS` for functions). Ports, timeouts, names, libraries and flags in this file may be wrong; do not build from it.

> Battle-tested, minimal-code patterns verified against upstream Go libraries, `gn-drive`, `backrest`, `arkeep`, and Windows Server 2016+ constraints.
> Companion to [GO_FINAL_ARCHITECTURE.md](GO_FINAL_ARCHITECTURE.md).

---

## 1. Windows Service + `System32` CWD Fix (`golang.org/x/sys/windows/svc`)

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
	_ "time/tzdata" // Embed IANA tzdata for Asia/Kolkata on Windows Server 2016

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
)

const serviceName = "AamBackupSvc"

type aamService struct {
	appDir string
	elog   *eventlog.Log
}

func main() {
	exePath, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	appDir := filepath.Dir(exePath)
	_ = os.Chdir(appDir) // Fix SCM C:\Windows\System32 CWD trap

	inService, err := svc.IsWindowsService()
	if err != nil {
		os.Exit(1)
	}
	if inService {
		elog, _ := eventlog.Open(serviceName)
		if elog != nil {
			defer elog.Close()
		}
		if err := svc.Run(serviceName, &aamService{appDir: appDir, elog: elog}); err != nil {
			if elog != nil {
				_ = elog.Error(1, fmt.Sprintf("svc.Run failed: %v", err))
			}
			os.Exit(1)
		}
		return
	}
	// Interactive CLI / subcommands (doctor, seed, backup, support-bundle, serve)
	runCLI(appDir, os.Args[1:])
}

func (s *aamService) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending, CheckPoint: 1, WaitHint: 10000}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var wg sync.WaitGroup
	httpSrv := &http.Server{Addr: "127.0.0.1:8443" /*, Handler: router */}

	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := httpSrv.ListenAndServeTLS("cert.pem", "key.pem"); err != nil && !errors.Is(err, http.ErrServerClosed) {
			if s.elog != nil {
				_ = s.elog.Error(1002, fmt.Sprintf("HTTPS server error: %v", err))
			}
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		runSchedulerAndHeartbeat(ctx)
	}()

	changes <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}
	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			changes <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending, CheckPoint: 1, WaitHint: 25000}
			cancel()
			shutCtx, shutCancel := context.WithTimeout(context.Background(), 20*time.Second)
			_ = httpSrv.Shutdown(shutCtx)
			shutCancel()

			done := make(chan struct{})
			go func() { wg.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(22 * time.Second):
			}
			changes <- svc.Status{State: svc.Stopped}
			return false, 0
		}
	}
	changes <- svc.Status{State: svc.Stopped}
	return false, 0
}
```

---

## 2. `rclone.exe` in a Windows Job Object (No `unsafe` Handle Cast)

```go
func runRcloneInJob(ctx context.Context, rclonePath string, extraEnv []string, args ...string) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("CreateJobObject: %w", err)
	}
	defer windows.CloseHandle(job) // Kills rclone + all children on cancel/timeout/panic

	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)),
	); err != nil {
		return fmt.Errorf("SetInformationJobObject: %w", err)
	}

	cmd := exec.CommandContext(ctx, rclonePath, args...)
	cmd.Env = append(os.Environ(), extraEnv...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start rclone: %w", err)
	}

	procHandle, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid),
	)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("OpenProcess: %w", err)
	}
	err = windows.AssignProcessToJobObject(job, procHandle)
	_ = windows.CloseHandle(procHandle)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("AssignProcessToJobObject: %w", err)
	}

	return cmd.Wait()
}
```

---

## 3. Machine-Scope DPAPI (`CryptProtectData` / `CryptUnprotectData`)

```go
func ProtectMachineSecret(plaintext []byte) ([]byte, error) {
	var in, out windows.DataBlob
	if len(plaintext) > 0 {
		in = windows.DataBlob{Size: uint32(len(plaintext)), Data: &plaintext[0]}
	}
	flags := uint32(windows.CRYPTPROTECT_LOCAL_MACHINE | windows.CRYPTPROTECT_UI_FORBIDDEN)
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, flags, &out); err != nil {
		return nil, fmt.Errorf("CryptProtectData: %w", err)
	}
	defer func() {
		if out.Data != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
		}
	}()
	res := make([]byte, out.Size)
	copy(res, unsafe.Slice(out.Data, out.Size))
	return res, nil
}

func UnprotectMachineSecret(ciphertext []byte) ([]byte, error) {
	var in, out windows.DataBlob
	var outName *uint16
	if len(ciphertext) > 0 {
		in = windows.DataBlob{Size: uint32(len(ciphertext)), Data: &ciphertext[0]}
	}
	if err := windows.CryptUnprotectData(&in, &outName, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, fmt.Errorf("CryptUnprotectData: %w", err)
	}
	defer func() {
		if out.Data != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
		}
		if outName != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(outName)))
		}
	}()
	res := make([]byte, out.Size)
	copy(res, unsafe.Slice(out.Data, out.Size))
	return res, nil
}
```

---

## 4. `modernc.org/sqlite` Dual-Pool + `sqlc` + `VACUUM INTO`

```go
const writerPragmas = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)&_txlock=immediate"
const readerPragmas = "_pragma=busy_timeout(5000)&_pragma=query_only(1)&_pragma=foreign_keys(1)&mode=ro"

func OpenSQLite(dbPath string) (writeDB, readDB *sql.DB, err error) {
	writeDB, err = sql.Open("sqlite", "file:"+dbPath+"?"+writerPragmas)
	if err != nil {
		return nil, nil, err
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)

	var qc string
	if err := writeDB.QueryRow("PRAGMA quick_check(1)").Scan(&qc); err != nil || qc != "ok" {
		_ = writeDB.Close()
		return nil, nil, fmt.Errorf("quick_check failed: %v (%s)", err, qc)
	}

	readDB, err = sql.Open("sqlite", "file:"+dbPath+"?"+readerPragmas)
	if err != nil {
		_ = writeDB.Close()
		return nil, nil, err
	}
	readDB.SetMaxOpenConns(4)
	readDB.SetMaxIdleConns(4)
	return writeDB, readDB, nil
}
```

---

## 5. `gocron/v2` + Clock-Jump Watcher + `gofrs/flock`

```go
// Strip monotonic clock with .Round(0) so NTP / VM-resume jumps are detected!
func watchForClockJumps(ctx context.Context, onJump func(delta time.Duration)) {
	const interval = 5 * time.Minute
	const grace = 30 * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	lastTick := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			delta := now.Round(0).Sub(lastTick.Round(0).Add(interval))
			lastTick = now
			if delta < 0 {
				delta = -delta
			}
			if delta >= grace {
				onJump(delta)
			}
		}
	}
}
```
* **Locking rule (`gofrs/flock`):** Call `fl.TryLockContext(ctx, 500*time.Millisecond)` and `defer fl.Unlock()`. **Never** call `os.Remove(lockPath)` on Windows (causes `ERROR_SHARING_VIOLATION` for concurrent contenders).

---

## 6. Transient Error Classification (`avast/retry-go/v4`)

```go
func isTransient(err error) bool {
	if err == nil {
		return false
	}
	var tpErr *textproto.Error
	if errors.As(err, &tpErr) {
		return tpErr.Code >= 400 && tpErr.Code < 500 // 4xx retry, 5xx fail-fast
	}
	var sqErr interface{ Code() int }
	if errors.As(err, &sqErr) {
		base := sqErr.Code() & 0xFF
		return base == 5 || base == 6 // SQLITE_BUSY / SQLITE_LOCKED
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return netErr.Timeout()
	}
	return false
}
```

---

## 7. `chi/v5` SSE Live Logs + Safe `os.OpenRoot` ZIP Restore

* **Router:** Use `r.Use(middleware.Compress(5, "text/html", "text/css", "application/json"))` (omits `text/event-stream` so SSE is never buffered).
* **Path-traversal guard:** Reject `\x00`, `filepath.VolumeName(rel) != ""`, `!filepath.IsLocal(cleaned)`, and open snapshot directories with Go 1.24+ `os.OpenRoot(baseDir)`.

---

## 8. `maroto/v2` Embedded Fonts (`embed.FS`)

```go
//go:embed assets/fonts/Roboto-Regular.ttf assets/fonts/Roboto-Bold.ttf
var fontFS embed.FS

func BuildFontRepo() ([]*entity.CustomFont, error) {
	reg, err := fontFS.ReadFile("assets/fonts/Roboto-Regular.ttf")
	if err != nil {
		return nil, err
	}
	bold, err := fontFS.ReadFile("assets/fonts/Roboto-Bold.ttf")
	if err != nil {
		return nil, err
	}
	repo := repository.New()
	repo.AddUTF8FontFromBytes("Roboto", fontstyle.Normal, reg)
	repo.AddUTF8FontFromBytes("Roboto", fontstyle.Bold, bold)
	return repo.Load()
}
```

---

## 9. Inno Setup Privileges (`secedit` Safe Append) & ACLs

```powershell
# Export -> append *SID -> import (NEVER overwrite existing SeServiceLogonRight / SeBackupPrivilege!)
$sid = (New-Object System.Security.Principal.NTAccount(".\AamBackupSvc")).Translate([System.Security.Principal.SecurityIdentifier]).Value
$inf = [IO.Path]::GetTempFileName(); $db = [IO.Path]::GetTempFileName()
secedit /export /cfg $inf /quiet
$lines = Get-Content $inf -Encoding Unicode
foreach ($priv in @("SeServiceLogonRight", "SeBackupPrivilege")) {
  for ($i = 0; $i -lt $lines.Count; $i++) {
    if ($lines[$i] -match "^\s*$priv\s*=" -and $lines[$i] -notmatch "\*?$sid") {
      $lines[$i] = "$($lines[$i]),*$sid"
    }
  }
}
$lines | Out-File $inf -Encoding Unicode -Force
secedit /configure /db $db /cfg $inf /areas USER_RIGHTS /quiet
Remove-Item $inf, $db -Force
```

```cmd
icacls "{app}\config.toml" /inheritance:r /grant:r "NT AUTHORITY\SYSTEM:(F)" "BUILTIN\Administrators:(F)" ".\AamBackupSvc:(R)"
icacls "{app}\gcs_key.json.dpapi" /inheritance:r /grant:r "NT AUTHORITY\SYSTEM:(F)" "BUILTIN\Administrators:(F)" ".\AamBackupSvc:(R)"
```
