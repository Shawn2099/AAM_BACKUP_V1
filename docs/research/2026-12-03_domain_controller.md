# Domain controller risks: time, snapshots, the one-time move (research, 2026-12-03)

Web research by Haiku agents for P168. Sources are Microsoft Learn and rclone.org unless noted. Anything marked UNVERIFIED had no source the agents could read. Nothing here is decided until the owner accepts it in `DECISIONS.md`.

## The client's server, as far as we know

From the survey (`docs/client server evidance/`, not committed): host is a domain controller of a small domain, Server 2016 Datacenter, 2 cores. W32Time runs; UDP 123 to time.windows.com and pool.ntp.org is open; the time skew check failed, so the clock offset and the configured time source are unknown. The survey lists only one DC, so it very likely holds the PDC emulator role and is the time source for every staff PC. Whether it is a virtual machine is not known. VSS service is stopped (normal; it starts on demand); all writers stable, including NTDS and DFS Replication. The drive listing is of D: (418 GB, 52 GB free); E: has 657 GB free.

## Time

Facts:

- The PDC emulator is meant to sync from an external source. If none is configured it runs on its own clock; `w32tm /resync` then re-reads that clock and fixes nothing. (learn.microsoft.com/en-us/windows-server/networking/windows-time-service/windows-time-service-tools-and-settings)
- `/resync` throws away the time service's error statistics and can step the clock (same page). Microsoft KB 976924 says time jumps on a DC can leave lingering objects and stop replication. The W32Time team blog calls a jump on the root PDC "catastrophic" for the whole domain.
- DCs correct at most 48 hours by default (MaxPos/NegPhaseCorrection 172,800 s); stand-alone servers 15 hours; members always. A larger error is rejected, not corrected. The trial box (stand-alone) shows 54,000 s = 15 hours, which matches.
- Kerberos allows 5 minutes of skew between machines, not against true time. A DC that is wrong but consistent with its own clients keeps working.
- No Microsoft guidance was found that forbids an application calling `/resync` (UNVERIFIED either way).
- An HTTP `Date` header is not an accepted source for setting time; it is usable only as a coarse one-second check.
- Read-only signals: `w32tm /query /status /verbose` (Source, Leap Indicator 3 = not synchronised, Last Successful Sync Time), `w32tm /query /source` (`Local CMOS Clock` = no external source), event log Time-Service IDs 29, 36, 142 (trouble), 35, 37 (recovered). Whether `w32tm /query` needs admin rights is UNVERIFIED; the service runs as LocalSystem, so it does not matter for us. Output may be localised: parse by field name.
- DC detection without network: `DsRoleGetPrimaryDomainInformation` (MachineRole) or `Win32_ComputerSystem.DomainRole` (4 or 5 = DC).

Conclusion: on a domain controller our program must not touch time at all. Changing the time of the PDC changes it for the whole office, and Microsoft documents real damage from jumps on DCs. This changes step 5 of P166 for DCs only.

## Snapshots

- Our product creates snapshots through WMI `Win32_ShadowCopy.Create` with context `ClientAccessible` (persistent, not auto-released). Whether that context involves writers (NTDS, DFSR, SQL) is being checked on the trial box (`experiments/2026-12-03_vss_writers_clientaccessible.md`).
- USN rollback comes from restoring or booting AD from a snapshot, not from creating or reading one (KB 875495). We never restore system state.
- When the diff area runs out of space, shadow copies of the volume are deleted, oldest first. With 52 GB free on D:, a busy day could cost our snapshot mid-run (seen as `snapshot_lost`).
- The diff area of D: can live on E: (`vssadmin add shadowstorage /for=D: /on=E: /maxsize=...`). This is an admin step at install, not something the program does. Existing "Previous Versions" copies of D: may disappear if the association is changed: check `vssadmin list shadows` first.
- Copy-on-write costs one extra read and write per first change of a block while the snapshot exists; no figures for 2 cores. Our snapshot lives only for the run.
- Check before install: ntds.dit, its logs and SYSVOL are not on the source drive.

## The one-time move into year folders, and the archive

- `--track-renames` pairs source-only and destination-only files by size and hash and renames them on the destination, instead of copy plus delete. It needs server-side copy or move on the destination. It keeps no state between runs and uses extra memory. Its interaction with `--backup-dir` is UNVERIFIED (trial box experiment running: `experiments/2026-12-03_track_renames_backupdir.md`).
- Earlier trial-box result (E3): with `--track-renames`, `_versions` stayed empty on renames (0 MB against 4,000 MB) with no timing difference. Do not use the `modtime` strategy.
- Sync keeps destination files that are excluded on the source side unless `--delete-excluded` is set; safer still is a destination path the nightly sync never targets.
- GCS minimum storage durations: Nearline 30 days, Coldline 90, Archive 365. Whether a move inside the bucket triggers early-deletion fees is UNVERIFIED.
