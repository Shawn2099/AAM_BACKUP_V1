# AAM follow-up survey 2

1. Copy `aam_survey2.ps1` to the server. Open PowerShell with "Run as administrator" (the script checks and stops if not elevated).
2. Run: `powershell -ExecutionPolicy Bypass -File .\aam_survey2.ps1` (optional `-OutDir C:\Temp`).
3. It takes up to about 25 minutes (mostly counting files in the folders of D: and E:; each folder is capped).
4. It is read-only: queries only. It creates no snapshots, changes no time settings, services or registry values, and measures no upload speed.
5. Send back the single file `aam_survey2_<date>_<time>.txt` written next to the script. It has no passwords or user lists.
6. The output contains host names, domain names and share paths. Never commit it to git.

Section 9 (look-alike names, issue #63) is a read-only walk of D: and E: (or the folders given with `-SourcePath`, e.g. `-SourcePath D:\Data`). It does not follow junctions or symlinks and skips folders it cannot read. It reports names in the same folder that differ only in Unicode form (for example "café.pdf" typed two ways) or case, because rclone treats those as one file and backs up only one. If it prints "these files would not all be backed up", rename one of each pair before install. The full list is in the output file.
