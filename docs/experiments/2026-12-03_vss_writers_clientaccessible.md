# VSS writers and ClientAccessible snapshots (trial box)

Date: 2026-12-03, about 22:46 to 22:48 IST. Box: `innovizta-server`, Windows Server 2016, workgroup (not a DC). Volume: `E:` NTFS, `\?\Volume{e49fba35-902b-4e37-808b-5d844c564aa2}\`.

## Short answer
- The snapshot was made with `Context = 'ClientAccessible'`. vssadmin shows it as **No writers**.
- No VSS, VolSnap or writer event appeared in the Application or System log during the create.
- The VolumeSnapshot-Driver log is enabled and had no event in the window.
- All 9 writers stayed `[1] Stable`, `No error`, before, after create and after delete.
- Microsoft docs agree: `VSS_CTX_CLIENT_ACCESSIBLE` sets `NO_WRITERS`.

## Commands (run as a script file over ssh, because the remote shell is PowerShell)
The create is the product call (`v2/internal/winsys/snapshot_vss.go`, `psCreate`):

    Invoke-CimMethod -Namespace 'root/cimv2' -ClassName 'Win32_ShadowCopy' -MethodName 'Create' -Arguments @{ Volume = 'E:\'; Context = 'ClientAccessible' }

Other commands: `vssadmin list writers`, `vssadmin list shadows`, `vssadmin list shadowstorage`, `Get-WinEvent -FilterHashtable @{LogName=...;StartTime=...;EndTime=...}`, and delete by ID:

    Get-CimInstance -Namespace root/cimv2 -ClassName Win32_ShadowCopy | ? { $_.ID -eq '{6477F799-9976-49D1-9DBA-EC925683E021}' } | % { Remove-CimInstance -InputObject $_ }

## 1. Writers before
Nine writers, each `State: [1] Stable`, `Last error: No error`: Task Scheduler, VSS Metadata Store, Performance Counters, System, ASR, Shadow Copy Optimization, Registry, COM+ REGDB, WMI. No NTDS, DFSR or SQL writer on this box (not a DC, SQLWriter service not installed). No shadows and no shadow storage existed on any volume.

## 2. Create
    RV=0 ID={6477F799-9976-49D1-9DBA-EC925683E021} ms=1529

The call took 1.5 s. Two earlier attempts failed with `0x8004102f Invalid method Parameter(s)` and created nothing (checked: no shadows listed). They came from my stdin script, whose volume string was wrongly escaped. The `E:\` form worked. I did not retest the GUID-path form in a clean run, so it is not proven here.

## 3. Events (22:46:50 to 22:47:30)
- Application: one event, `Microsoft-Windows-CAPI2 513` at 22:47:11: "Cryptographic Services failed while processing the OnIdentity() call in the System Writer Object." It came 4 s after the create, when `vssadmin list writers` ran. It appeared again at 22:47:38 during the delete script's `list writers`. It is a writer-query side effect, not caused by Create. Not proven either way.
- System: only `DistributedCOM 10016` (permission noise), no VSS or VolSnap.
- `Microsoft-Windows-VolumeSnapshot-Driver/Operational`: enabled, 582 records, zero in the window.
- No freeze or thaw events for any writer.

## 4. `vssadmin list shadows` (key evidence)
    Shadow Copy ID: {6477f799-9976-49d1-9dba-ec925683e021}
       Original Volume: (E:)\?\Volume{e49fba35-902b-4e37-808b-5d844c564aa2}\
       Shadow Copy Volume: \?\GLOBALROOT\Device\HarddiskVolumeShadowCopy101
       Provider: 'Microsoft Software Shadow Copy provider 1.0'
       Type: ClientAccessible
       Attributes: Persistent, Client-accessible, No auto release, No writers, Differential

Side effect: shadow storage did not exist before. Create made one for E: on E: itself (used 1.64 MB, allocated 992 MB, max 20.0 GB, 10%). I changed no setting; Windows chose the defaults. After delete, `list shadowstorage` showed none again.

## 5. Delete and after
Deleted by ID at 22:47:38. `found=1`. `list shadows` then: "No items found". Writers after: still 9 Stable, No error. Temp scripts on the box were removed. AamBackup was not touched. No restart.

## Microsoft docs
- https://learn.microsoft.com/en-us/windows/win32/api/vss/ne-vss-vss_snapshot_context : CLIENT_ACCESSIBLE is "created without writer involvement"; CLIENT_ACCESSIBLE_WRITERS is "created with writer involvement".
- https://learn.microsoft.com/en-us/windows/win32/api/vss/ne-vss-vss_volume_snapshot_attributes : the "automatically set" notes give `PERSISTENT` (0x1), `CLIENT_ACCESSIBLE` (0x4) and `NO_AUTO_RELEASE` (0x8) to both client-accessible contexts. `NO_WRITERS` (0x10) is set for CLIENT_ACCESSIBLE and is not listed for CLIENT_ACCESSIBLE_WRITERS. So CLIENT_ACCESSIBLE = 0x1D by derivation; the docs do not print the sum.

## Proven vs not proven
Proven on this box: no writer involvement, no writer state change, no events, "No writers" attribute, 1.5 s create.
Not proven: behaviour on a real DC. The box has no NTDS or DFSR writer, so we saw no writer ignore the snapshot, only the docs plus the "No writers" flag say none is called. The filesystem driver still holds I/O briefly during any snapshot; not measured. The GUID-path volume form was not retested. Only the empty-shadow-storage case was seen; with existing storage the result may differ.
