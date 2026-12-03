# Old AAM versions stopped and disabled on the trial box (2026-12-04)

Box: `innoviztawinserver2016` (Windows Server 2016). Owner request: stop and disable old AAM Backup until v2 passes its 14-day test. Nothing deleted or uninstalled, no reboot, no files touched under `C:\AAMBackup`, `C:\AAMBackup_v113`, `C:\Program Files\AAM Backup`. Firewall rules untouched.

## Services

| Name | Display name | Binary | Before (state / start) | After (state / start) | Old recovery (reset 86400 unless noted) | Recovery after |
|---|---|---|---|---|---|---|
| AamBackup | AAM Backup Service | `C:\Program Files\AAM Backup\aam.exe` | Running / Automatic | Stopped / Disabled | restart 60 s, 300 s, 900 s | none, reset 0 |
| AamBackupAgent | AAM Backup Agent | `C:\AAMBackup\deploy\bin\nssm.exe` | Stopped / Disabled | Stopped / Disabled | restart 60 s, 90 s, 120 s | none, reset 0 |
| AamChaosAgent | CHAOS Backup Agent (test) | `C:\AAMBackup\deploy\bin\nssm.exe` | Stopped / Disabled | Stopped / Disabled | none (reset 0) | unchanged |
| AamChaosServer | CHAOS Prefect Server (test) | `C:\AAMBackup\deploy\bin\nssm.exe` | Stopped / Disabled | Stopped / Disabled | none (reset 0) | unchanged |
| AamF4Rig | AAM F4 Rig (isolated) | `C:\Users\Administrator\Desktop\development\deploy\bin\nssm.exe` | Stopped / Disabled | Stopped / Disabled | none (reset 0) | unchanged |
| AamPrefectServer | AAM Prefect Server | `C:\AAMBackup\deploy\bin\nssm.exe` | Stopped / Disabled | Stopped / Disabled | restart 30 s, 60 s, 60 s | none, reset 0 |
| AamWatchdog | AAM Backup Watchdog | `C:\AAMBackup\deploy\bin\nssm.exe` | Stopped / Disabled | Stopped / Disabled | restart 15 s, 30 s, 30 s | none, reset 0 |

Only AamBackup was actually running; it stopped cleanly. The other six were already Stopped and Disabled before this change (so their "original start type" is Disabled).

## Scheduled tasks

| Task | Before | After | Next run before | Last run |
|---|---|---|---|---|
| `\AAM Seed Test Files` (name has no "Ready"; "Ready" was its state) | Ready | Disabled | 2026-12-04 12:00:30 | 2026-12-03 12:00:30 |
| `\AAM\Watchdog` | Ready | Disabled | 2026-12-04 01:31:01 (runs about every 10 min) | 2026-12-04 01:21:51 |

## Processes after

No `aam`, `python`, `pythonw`, `rclone`, `nssm` or `prefect` process, and nothing running from a path containing `AAM`. Nothing had to be killed.

## Firewall rules (left as is, all Enabled, Inbound, Allow)

- AAM Backup Dashboard (Port 8080)
- AAM Prefect Server
- AAM Backup Dashboard

## Commands to re-enable later (run on the box, elevated PowerShell)

Only `AamBackup` was Automatic and running. Others were Disabled before; leave them Disabled unless needed.

```powershell
# Tasks
Enable-ScheduledTask -TaskPath '\AAM\' -TaskName 'Watchdog'
Enable-ScheduledTask -TaskPath '\'     -TaskName 'AAM Seed Test Files'

# AamBackup: start type, recovery, start
Set-Service AamBackup -StartupType Automatic
sc.exe failure AamBackup reset= 86400 actions= restart/60000/restart/300000/restart/900000
Start-Service AamBackup

# Recovery only (services stay Disabled)
sc.exe failure AamBackupAgent   reset= 86400 actions= restart/60000/restart/90000/restart/120000
sc.exe failure AamPrefectServer reset= 86400 actions= restart/30000/restart/60000/restart/60000
sc.exe failure AamWatchdog      reset= 86400 actions= restart/15000/restart/30000/restart/30000
# To re-enable any of those: Set-Service <name> -StartupType Disabled is the current value; use Manual or Automatic as desired.
```

Note: clearing recovery needed `cmd.exe /c "sc.exe failure <name> reset= 0 actions= """""` because PowerShell 5.1 drops an empty-string argument.
