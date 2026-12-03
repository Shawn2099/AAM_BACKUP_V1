# Prints a lab lane's product database (a copy of <lab home>\aam.db with its -wal and -shm files), read only,
# for judging a lab day by hand: runs, incidents, notifications (mails), snapshots, skipped paths, decisions.
# Empty columns are left out. Usage: python -I tools/harness/lab_db_dump.py <folder holding aam.db> [table ...]
import sqlite3
import sys

folder = sys.argv[1]
tables = sys.argv[2:] or ["runs", "incidents", "notifications", "snapshots", "skipped_paths", "decisions"]
c = sqlite3.connect("file:" + folder.rstrip("/\\") + "/aam.db?mode=ro", uri=True)
c.row_factory = sqlite3.Row
for t in tables:
    rows = list(c.execute(f"select * from {t}"))
    print(f"== {t} ({len(rows)})")
    for r in rows:
        print({k: r[k] for k in r.keys() if r[k] not in (None, "", 0)})
