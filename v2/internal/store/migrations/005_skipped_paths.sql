-- 005_skipped_paths.sql: paths the skip rerun left out, per destination and year (ARCHITECTURE s6 [d6]).
-- One row per (target, fy, path), path compared without case. first_night and last_night are the nights
-- (YYYY-MM-DD, Indian time, the evening the night began) the path was first and last skipped; streak is the
-- number of nights in a row up to last_night. It drives "skipped 3 nights is critical" and one mail per run.
CREATE TABLE skipped_paths (
    id INTEGER PRIMARY KEY,
    target TEXT NOT NULL,
    fy TEXT NOT NULL DEFAULT '',
    path TEXT NOT NULL,
    path_key TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('file', 'folder')),
    msg TEXT NOT NULL DEFAULT '',
    first_night TEXT NOT NULL,
    last_night TEXT NOT NULL,
    nights INTEGER NOT NULL DEFAULT 1,
    streak INTEGER NOT NULL DEFAULT 1,
    first_run_id INTEGER REFERENCES runs(id) ON DELETE SET NULL,
    last_run_id INTEGER REFERENCES runs(id) ON DELETE SET NULL
);

CREATE UNIQUE INDEX skipped_paths_key ON skipped_paths(target, fy, path_key);
