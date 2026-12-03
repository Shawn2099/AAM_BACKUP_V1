# NAS Restore Runbook

1. Open **Start Menu -> AAM Backup -> Restore AAM Backup** (or run `aam.exe restore` from a command prompt).
2. If prompted for administrator rights, press **Enter** and accept the Windows UAC prompt.
3. Choose the **NAS** backup target when asked which target to restore from.
4. Choose the **Financial Year (FY)** and folder (or press Enter for everything) to restore.
5. Enter an **empty destination folder** on a local drive (never the live data folder or a mapped NAS drive).
6. Wait for `Done. N files restored.` before pressing Enter to close the window.
   - `aam restore` uses `--ignore-existing` and never overwrites existing files.
   - A restore log is written under `C:\AAMRestore\<timestamp>.restore-log`.
