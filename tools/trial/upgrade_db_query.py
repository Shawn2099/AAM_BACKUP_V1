# Read-only queries for the night-7 upgrade scripts (upgrade_rehearsal.ps1, upgrade_real_night7.ps1).
# It reads a COPY of the product database (aam.db with its -wal and -shm files, copied by the caller into
# <folder>); it never opens the live database. Usage:
#   python -I upgrade_db_query.py <folder holding aam.db> runs [N]      last N runs (default 15), all jobs
#   python -I upgrade_db_query.py <folder holding aam.db> busy          RUNNING or QUEUED runs, all jobs
#   python -I upgrade_db_query.py <folder holding aam.db> incidents     open incidents (closed_at empty)
#   python -I upgrade_db_query.py <folder holding aam.db> run <id>      one run
# Output: one header line, then one tab-separated line per row. Exit 0 on success, 2 when the database
# cannot be read (callers treat that as "not known", which means NO-GO).
import sqlite3
import sys

RUN_COLS = ["id", "job", "target", "fy", "trigger", "reason", "status", "status_reason", "mode",
            "scheduled_for", "enqueued_at", "not_before", "started_at", "ended_at", "app_version"]
INC_COLS = ["key", "fault_code", "target", "fy", "job", "critical", "opened_at", "closed_at"]


def emit(cols, rows):
    print("\t".join(cols))
    for r in rows:
        print("\t".join("" if r[c] is None else str(r[c]).replace("\t", " ").replace("\n", " ") for c in cols))


def main():
    if len(sys.argv) < 3:
        print("usage: upgrade_db_query.py <folder> runs [N] | busy | incidents | run <id>", file=sys.stderr)
        return 2
    folder, what = sys.argv[1], sys.argv[2]
    try:
        c = sqlite3.connect("file:" + folder.rstrip("/\\") + "/aam.db?mode=ro", uri=True)
        c.row_factory = sqlite3.Row
        rc = ", ".join('"trigger"' if x == "trigger" else x for x in RUN_COLS)
        if what == "runs":
            n = int(sys.argv[3]) if len(sys.argv) > 3 else 15
            rows = list(c.execute(f"select {rc} from runs order by id desc limit ?", (n,)))
            emit(RUN_COLS, list(reversed(rows)))
        elif what == "busy":
            rows = list(c.execute(f"select {rc} from runs where status in ('RUNNING','QUEUED') order by id"))
            emit(RUN_COLS, rows)
        elif what == "incidents":
            ic = ", ".join('"key"' if x == "key" else x for x in INC_COLS)
            rows = list(c.execute(f"select {ic} from incidents where closed_at is null or closed_at = '' order by opened_at"))
            emit(INC_COLS, rows)
        elif what == "run":
            rows = list(c.execute(f"select {rc} from runs where id = ?", (int(sys.argv[3]),)))
            emit(RUN_COLS, rows)
        else:
            print("unknown query " + what, file=sys.stderr)
            return 2
    except Exception as e:  # noqa: BLE001 - any failure means "not known"
        print("DBERROR " + type(e).__name__ + ": " + str(e), file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
