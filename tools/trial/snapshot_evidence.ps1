# Morning-check helper, run ON THE BOX (elevated): copies the live evidence (database with -wal/-shm, program
# log, flow trace, run logs, mail-related state, churn log) into C:\aam_trial_evidence\<yyyyMMdd_HHmm>\ and dumps
# runs / incidents / notifications from the database COPY. It never deletes or changes anything (owner rule: no
# evidence is ever deleted on the trial box); each call makes a new dated folder. Needs C:\v2trial\lab_db_dump.py.
$ErrorActionPreference = 'Continue'
$dst = "C:\aam_trial_evidence\$(Get-Date -Format yyyyMMdd_HHmm)"
New-Item -ItemType Directory -Force "$dst\db" | Out-Null
Copy-Item C:\ProgramData\AAM\aam.db* "$dst\db" -ErrorAction SilentlyContinue
Copy-Item C:\ProgramData\AAM\logs "$dst\logs" -Recurse -ErrorAction SilentlyContinue
Copy-Item C:\ProgramData\AAM\trace "$dst\trace" -Recurse -ErrorAction SilentlyContinue
Copy-Item C:\ProgramData\AAM\run_logs "$dst\run_logs" -Recurse -ErrorAction SilentlyContinue
Copy-Item C:\ProgramData\AAM\install-report-*.txt $dst -ErrorAction SilentlyContinue
Copy-Item C:\v2trial\churn.log $dst -ErrorAction SilentlyContinue
& 'C:\Program Files\Python312\python.exe' -I C:\v2trial\lab_db_dump.py "$dst\db" > "$dst\db_dump.txt" 2>&1
& 'C:\Program Files\AAM Backup\aam.exe' doctor > "$dst\doctor.txt" 2>&1
"evidence copied to $dst"
Get-Content "$dst\db_dump.txt" | Select -First 60 | % { if ($_.Length -gt 300) { $_.Substring(0, 300) } else { $_ } }
