# AAM follow-up survey 2

1. Copy `aam_survey2.ps1` to the server. Open PowerShell with "Run as administrator" (the script checks and stops if not elevated).
2. Run: `powershell -ExecutionPolicy Bypass -File .\aam_survey2.ps1` (optional `-OutDir C:\Temp`).
3. It takes up to about 25 minutes (mostly counting files in the folders of D: and E:; each folder is capped).
4. It is read-only: queries only. It creates no snapshots, changes no time settings, services or registry values, and measures no upload speed.
5. Send back the single file `aam_survey2_<date>_<time>.txt` written next to the script. It has no passwords or user lists.
6. The output contains host names, domain names and share paths. Never commit it to git.
