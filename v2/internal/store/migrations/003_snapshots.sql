-- 003_snapshots.sql: ledger of the source snapshots this install made (ARCHITECTURE s5, P67).
-- Only IDs written here are ever deleted by the program; snapshots of anyone else are never touched.
--
-- A row is written in state 'creating' with a fresh token BEFORE Windows is asked for the snapshot, and
-- gets the snapshot ID ('active') as soon as it is known. If the program dies between the two, the row
-- stays 'creating' without an ID; it is closed as 'abandoned' later and the snapshot (if Windows made one)
-- is reported, never deleted, because its ID was not recorded.
CREATE TABLE snapshots (
    id INTEGER PRIMARY KEY,
    token TEXT NOT NULL UNIQUE,
    shadow_id TEXT,
    volume TEXT NOT NULL,
    device_path TEXT,
    run_id INTEGER REFERENCES runs(id) ON DELETE SET NULL,
    state TEXT NOT NULL CHECK (state IN ('creating', 'active', 'deleted', 'abandoned')),
    intent_at TEXT NOT NULL,
    created_at TEXT,
    deleted_at TEXT,
    note TEXT NOT NULL DEFAULT '',
    CHECK (state IN ('creating', 'abandoned') OR shadow_id IS NOT NULL),
    CHECK (state <> 'abandoned' OR shadow_id IS NULL)
);

CREATE UNIQUE INDEX snapshots_shadow_id ON snapshots(shadow_id) WHERE shadow_id IS NOT NULL;
