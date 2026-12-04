# AAM Backup

AAM Backup v2 is a single Windows service (`aam.exe`, written in Go) that mirrors a source folder to a NAS (SMB) and to a Google Cloud Storage bucket, using a pinned `rclone.exe` v1.76.0. It adds safety guards, Indian financial-year handling (April to March, IST), e-mail alerts, reports and an HTTPS dashboard. Targets: Windows Server 2016 and Windows 10/11.

## Versions

| Version | What it is |
|---|---|
| v0 | The first version: Python code, the `main` branch (tag `v0.0`). |
| v1 | The Python and Prefect version with financial-year overlap (tag `v1`). |
| v2 | This Go rewrite (2.0.0, 2.0.1, 2.0.2, 2.0.3 and on). Working branch: `aam-rclone-go`. |

See [CHANGELOG.md](CHANGELOG.md) for what changed in each v2 release.

## Project status

A pilot install runs the 2.0.x line. A 14-night real-server trial is in progress; v1 final is planned after it. A feature freeze is in force: refinement comes from simulation, real runs, tests and bug fixes. Ransomware protection is out of scope.

## How we work

- **Issues** track every finding and task. Labels give type (`bug`, `enhancement`, `documentation`, `harness`), severity, and `needs decision` where the owner must rule.
- **Milestones** group the work: Pilot 2.0.3, v1 final, Later.
- **Pull requests** use the template: summary, linked issues (`Fixes #`), tests run, risk and rollback, docs updated. Nothing merges without green checks.
- Decisions are written in `docs/DECISIONS.md`; findings in `docs/reviews/FINDINGS_TRACKER.md`.

## Build and test

Run Go commands from `v2/`:

```powershell
go test ./...
go vet ./...
```

From the repository root:

```powershell
.\tools\ci.ps1      # vet, livebox vet, tests, govulncheck if installed
.\tools\build.ps1   # dist\aam.exe (windows/amd64); needs v2\third_party\rclone\v1.76.0\rclone.exe
```

## Documents

Start with `docs/PROGRESS.md` (live pick-up page), then `docs/CONTEXT.md`, `docs/DECISIONS.md`, `docs/PRD.md`, `docs/ARCHITECTURE.md`, `docs/STATUS.md`. Operator guide: `docs/RUNBOOK.md`.
