# Research: running and installing the product (service, recovery, scheduling, installer, signing, heartbeat, logs)

Date: 2026-12-03. Scope: Windows service hosting, recovery, Task Scheduler, Go scheduling, installers and upgrades, code signing, heartbeat, Event Log, log rotation. Status is from the sources cited; "not verified" marks anything not confirmed. No project or personal details were sent to any website.

## 0. Findings that need action

1. **Recovery never gives up.** `v2/internal/setup/service.go:23-27` sets three restart actions (1, 5, 15 min). The SCM repeats the last action once failures exceed the array length ([SERVICE_FAILURE_ACTIONS](https://learn.microsoft.com/en-us/windows/win32/api/winsvc/ns-winsvc-service_failure_actionsa): "If N is greater than cActions, the service controller repeats the last action"). So the service restarts every 15 minutes forever, which contradicts P94 (give up after 3 restarts and mail). Fix: add a fourth `NoAction` entry (`winsys/service_windows.go:182-185` maps only "restart", so it needs a new type). The non-crash flag is already TRUE (`setup/service.go:28`), which matches [SERVICE_FAILURE_ACTIONS_FLAG](https://learn.microsoft.com/en-us/windows/win32/api/winsvc/ns-winsvc-service_failure_actions_flag).
2. **Windows Server 2016 extended support ends 13 Jan 2027**, about six weeks from today. After that only paid ESU years remain ([Lifecycle](https://learn.microsoft.com/en-us/lifecycle/products/windows-server-2016)). This affects the client's machine and the P64 promise. Flag to the owner.
3. **Artifact Signing is not usable for this firm as things stand**: see section 5.

## 1. Service hosting

| Candidate | Replaces | OS | Licence | Last release | Verdict and reason |
|---|---|---|---|---|---|
| golang.org/x/sys/windows/svc (and `svc/mgr`) | Already used: `winsys/service_windows.go` (`svc.Run`, `mgr` calls) | Go toolchain targets; Windows service API is old | BSD-3-Clause ([pkg.go.dev](https://pkg.go.dev/golang.org/x/sys/windows/svc)) | Page shows v0.50.0 published 6 Nov 2026; repo pins v0.49.0 in `v2/go.mod` | **USE.** Already the right layer; it provides `Handler`/`Run` and recovery via `mgr`. Keep. |
| kardianos/service | Would replace `winsys/service_windows.go` install/run code | Windows, Linux, macOS | zlib ([GitHub](https://github.com/kardianos/service)) | No GitHub releases; date not shown (not verified) | **NO.** Second abstraction over what x/sys already gives us; cross-platform support is not needed. |
| WinSW (winsw/winsw) | Would replace the native service registration | Windows (.NET) | MIT, Copyright 2008-2020 ([LICENSE](https://github.com/winsw/winsw/blob/master/LICENSE.txt)) | v2.14.2, 29 Nov 2026 ([releases](https://github.com/winsw/winsw/releases)) | **NO.** Adds a second binary and XML config and a wrapper process. We already have a native service. |
| NSSM | Same | Windows | Not verified (nssm.cc page did not show version or licence) | Not verified | **NO.** Not verified; also a wrapper process. |

Also from [SCM](https://learn.microsoft.com/en-us/windows/win32/services/service-control-manager): the SCM only sees process exit, so a *hung* service is invisible to recovery. The watchdog kill (P98) is still needed.

## 2. Service recovery and Task Scheduler

| Candidate | Replaces | OS | Licence | Verdict and reason |
|---|---|---|---|---|
| SCM failure actions (ChangeServiceConfig2) | Already used: `setup/service.go:9-28`, `winsys/service_windows.go:168-197` | Server 2003+ ([docs](https://learn.microsoft.com/en-us/windows/win32/api/winsvc/ns-winsvc-service_failure_actionsa)) | OS feature | **USE** with fix in section 0.1. Reset period 24 h is correct. |
| Task Scheduler restart-on-failure (`RestartOnFailure`, Count, Interval 1 min to 31 days) | Nothing today; the watchdog is a task already | Task Scheduler 2.0 needs Server 2008+ ([docs](https://learn.microsoft.com/en-us/windows/win32/taskschd/task-scheduler-start-page)) | OS feature | **NO for replacing the watchdog.** It restarts the watchdog task, not the service, and cannot detect a frozen service. Keep the watchdog (`watchdog/watchdog.go`, `setup/task.go`). |
| Task Scheduler as the scheduler (triggers, repetition, `MultipleInstancesPolicy`, `ExecutionTimeLimit`) | `core/sched` (minute tick and DB) | Server 2008+ | OS feature | **NO.** Decided design (P53, ARCH section 3): the schedule and missed-run logic live in the DB and need the `runs` table. Task Scheduler cannot know what ran. Keep the existing watchdog task (`winsys/task_windows.go`, which already uses `schtasks /XML`). |

Schema facts for `RestartOnFailure` and `MultipleInstancesPolicy` came from a search snippet and were not fetched directly: [RestartOnFailure](https://learn.microsoft.com/en-us/windows/win32/taskschd/taskschedulerschema-restartonfailure-settingstype-element).

## 3. Go scheduling libraries

| Candidate | Replaces | Licence | Last release | Verdict and reason |
|---|---|---|---|---|
| robfig/cron v3 | Would replace `core/sched` tick | MIT ([repo](https://github.com/robfig/cron)) | Not shown (not verified) | **NO.** In-memory cron; the product needs due-time vs `runs` table logic, which the library does not give. ARCH section 1 states "no scheduler library" as a design rule. |
| go-co-op/gocron | Same | MIT ([repo](https://github.com/go-co-op/gocron)) | Not shown (not verified) | **NO.** Same reason. |

## 4. Installers and upgrades

| Candidate | Replaces | Licence | Latest | Verdict and reason |
|---|---|---|---|---|
| Inno Setup (current, `v2/installer/aam.iss`) | Is the installer | Own licence, not named on the page (LICENSE.TXT linked, not read; not verified as OSI) ([isinfo](https://jrsoftware.org/isinfo.php)) | 7.1.1, 28 Oct 2026 | **USE.** Already in place; `PrivilegesRequired=admin`, uninstall runs `aam uninstall --keep-data`. Silent install: `/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /LOG="path"` ([cmdline](https://jrsoftware.org/ishelp/topic_setupcmdline.htm)). `[Setup] CloseApplications` uses Restart Manager ([docs](https://jrsoftware.org/ishelp/topic_setup_closeapplications.htm)) but the page does not say it stops services (not verified), so keep an explicit service stop (for example in `PrepareToInstall`, calling `aam`). |
| WiX v4/v5/v7 (MSI) | Would replace the EXE installer | Not verified (redirect not followed; licence page moved to docs.firegiant.com) | v7.0.1, 26 Oct 2026 ([releases](https://github.com/wixtoolset/wix/releases)) | **NO.** Owner decision C6 requires an EXE install. MSI would give built-in service control and rollback, but that is a rewrite for no required gain. |
| Custom upgrade code (`setup/upgrade.go`: atomic copy, maintenance flag, fsync rename) | Could be partly replaced by Inno file-replace features | n/a | n/a | **MAYBE.** Inno's "restart replace" behaviour for in-use files is not verified here. Keep the custom code until a test on Server 2016 shows Inno does the job. |

Rollback: neither Inno Setup nor this check gave a documented rollback. Keep the existing `setup/rollback.go` (not reviewed in depth).

## 5. Code signing

| Candidate | Replaces | Verdict and reason |
|---|---|---|
| signtool (Windows SDK) | Already wrapped by `tools/sign.ps1` | **USE.** Use `/fd SHA256 /td SHA256 /tr <timestamp URL>`; `/fd` and `/td` are required in current SDKs ([SignTool](https://learn.microsoft.com/en-us/windows/win32/seccrypto/signtool)). Sign both `aam.exe` and the installer. |
| Azure Artifact Signing (formerly Trusted Signing) | Would supply the certificate | **NO for now.** Public Trust organisations must be in a listed country (US, Canada, EU, UK, Australia, NZ, Japan, Korea, Singapore, Switzerland, Norway, Israel). Individuals must be in US or Canada ([quickstart](https://learn.microsoft.com/en-us/azure/artifact-signing/quickstart)). Check eligibility before relying on it; if not eligible, buy a standard code-signing certificate (not verified: provider and price). |

## 6. Heartbeat (outside monitor)

| Candidate | Replaces | Licence | Verdict and reason |
|---|---|---|---|
| healthchecks.io hosted, free Hobbyist tier | Optional outside heartbeat (P61, P100) | Hosted service; free tier 20 checks ([pricing](https://healthchecks.io/pricing/)) | **MAYBE.** Fits the optional provision: `notifications.healthcheck_url` already exists (`v2/internal/config/config.go:104`). Ping with GET, `/start`, `/fail` ([HTTP API](https://healthchecks.io/docs/http_api/)). Sends only a random ping key; no project data. Not needed for v1 (P100). |
| healthchecks self-hosted | Same | BSD-3 ([repo](https://github.com/healthchecks/healthchecks)) | **NO.** Needs Python 3.12+, Django 6, PostgreSQL or MySQL, and a running `sendalerts` process ([self-hosted](https://healthchecks.io/docs/self_hosted/)). Far heavier than the product. |

## 7. Windows Event Log

| Candidate | Replaces | Verdict and reason |
|---|---|---|
| `golang.org/x/sys/windows/svc/eventlog` (`InstallAsEventCreate`) | Already used: `winsys/eventlog_windows.go` | **USE.** Event Logging API docs say Vista and later should use the Windows Event Log ([docs](https://learn.microsoft.com/en-us/windows/win32/eventlog/event-logging)). EventCreate-based sources are fine for short messages. Keep. |

## 8. Log rotation

| Candidate | Replaces | Licence | Last release | Verdict and reason |
|---|---|---|---|---|
| gopkg.in/natefinch/lumberjack.v2 | Would replace `applog/applog.go` `rotatingHandler` | MIT | v2.2.1, 6 Feb 2023 ([pkg.go.dev](https://pkg.go.dev/gopkg.in/natefinch/lumberjack.v2)) | **NO.** Lumberjack rotates by size and age. The product rotates at IST midnight (`applog.go:1`), which lumberjack does not do. Keep the existing handler. |

## 9. Unverified or still open

- kardianos and robfig/gocron release dates; NSSM version and licence; WiX licence (redirect not followed).
- Whether Inno Setup's Restart Manager stops Windows services (docs silent).
- Whether `RestartOnFailure` details match the schema page (only a search snippet).
- Fresh test on Windows Server 2016 for the recovery fix in section 0.1.
