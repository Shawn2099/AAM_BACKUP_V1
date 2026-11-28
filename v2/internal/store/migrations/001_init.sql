-- 001_init.sql: initial AAM v2 SQLite schema (03 s3)

CREATE TABLE runs (
    id INTEGER PRIMARY KEY,
    job TEXT NOT NULL,
    target TEXT NOT NULL DEFAULT '',
    fy TEXT NOT NULL DEFAULT '',
    pass_order INTEGER NOT NULL DEFAULT 0,
    "trigger" TEXT NOT NULL,
    reason TEXT,
    scheduled_for TEXT NOT NULL,
    enqueued_at TEXT NOT NULL,
    not_before TEXT,
    deadline_at TEXT,
    status TEXT NOT NULL,
    status_reason TEXT,
    phase TEXT NOT NULL DEFAULT '',
    mode TEXT,
    started_at TEXT,
    sync_started_at TEXT,
    ended_at TEXT,
    boot_id TEXT,
    pid INTEGER,
    app_version TEXT NOT NULL,
    rclone_version TEXT,
    files_transferred INTEGER,
    bytes_transferred INTEGER,
    files_deleted INTEGER,
    planned_deletes INTEGER,
    dest_files INTEGER,
    errors INTEGER,
    fault_code TEXT,
    decision_id INTEGER,
    run_dir TEXT,
    detail_json TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX runs_occ ON runs(job, target, scheduled_for);
CREATE INDEX runs_good ON runs(target, fy, status, started_at);
CREATE INDEX runs_open ON runs(status, not_before, id) WHERE status IN ('QUEUED', 'RUNNING');

CREATE TABLE decisions (
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,
    target TEXT NOT NULL,
    fy TEXT NOT NULL DEFAULT '',
    params_json TEXT NOT NULL,
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT,
    state TEXT NOT NULL,
    used_run_id INTEGER
);

CREATE INDEX decisions_open ON decisions(target, fy, kind, state);

CREATE TABLE incidents (
    "key" TEXT PRIMARY KEY,
    class TEXT NOT NULL,
    kind TEXT NOT NULL,
    critical INTEGER NOT NULL DEFAULT 0,
    fault_code TEXT NOT NULL,
    target TEXT NOT NULL DEFAULT '',
    fy TEXT NOT NULL DEFAULT '',
    job TEXT NOT NULL DEFAULT '',
    guard TEXT,
    opened_at TEXT NOT NULL,
    last_run_id INTEGER,
    first_mailed_at TEXT,
    last_sent_at TEXT,
    sends INTEGER NOT NULL DEFAULT 0,
    held_until TEXT,
    followup_run_id INTEGER,
    closed_at TEXT,
    close_note TEXT,
    root_message_id TEXT,
    detail_json TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX incidents_open ON incidents(target, closed_at);

CREATE TABLE notifications (
    id INTEGER PRIMARY KEY,
    incident_key TEXT,
    kind TEXT NOT NULL,
    audience TEXT NOT NULL,
    subject TEXT NOT NULL,
    outcome TEXT NOT NULL,
    error TEXT,
    smtp_code INTEGER,
    message_id TEXT,
    run_id INTEGER,
    created_at TEXT NOT NULL
);

CREATE TABLE settings (
    "key" TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE config_changes (
    id INTEGER PRIMARY KEY,
    at TEXT NOT NULL,
    actor TEXT NOT NULL,
    diff_json TEXT NOT NULL
);

INSERT OR REPLACE INTO settings("key", value) VALUES('min_reader_version', '1');
