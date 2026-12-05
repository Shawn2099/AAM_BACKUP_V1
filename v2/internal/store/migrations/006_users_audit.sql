-- 006_users_audit.sql: exactly one Admin, any number of named Users, and the record of who did or approved what.
--
-- min_reader_version is NOT raised: these are new tables only, so an older program still opens the database
-- and rollback keeps working. The old dashboard hashes (settings admin_hash, viewer_hash) are COPIED, never
-- moved, for the same reason.
CREATE TABLE users (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    name_key TEXT NOT NULL, -- lower case of the trimmed name (password.NameKey)
    role TEXT NOT NULL CHECK (role IN ('admin', 'user')),
    hash TEXT NOT NULL,
    epoch INTEGER NOT NULL DEFAULT 1,
    must_change INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    created_by TEXT NOT NULL DEFAULT '',
    password_changed_at TEXT,
    last_login_at TEXT,
    removed_at TEXT,
    removed_by TEXT,
    from_upgrade INTEGER NOT NULL DEFAULT 0
);

-- A removed user keeps its row; its name is free again.
CREATE UNIQUE INDEX users_name_active ON users(name_key) WHERE removed_at IS NULL;
-- At most one active Admin.
CREATE UNIQUE INDEX users_one_admin ON users(role) WHERE role = 'admin' AND removed_at IS NULL;

CREATE TABLE audit_events (
    id INTEGER PRIMARY KEY,
    at TEXT NOT NULL,
    actor_kind TEXT NOT NULL CHECK (actor_kind IN ('web', 'cli', 'setup', 'system')),
    actor_id INTEGER,
    actor_name TEXT NOT NULL DEFAULT '',
    actor_role TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    target TEXT NOT NULL DEFAULT '',
    detail_json TEXT NOT NULL DEFAULT '{}',
    remote TEXT NOT NULL DEFAULT '',
    outcome TEXT NOT NULL DEFAULT 'ok'
);

CREATE INDEX audit_events_at ON audit_events(at);

-- An audit row is never changed. Old rows are only deleted by the retention purge.
CREATE TRIGGER audit_events_no_update BEFORE UPDATE ON audit_events
BEGIN
    SELECT RAISE(ABORT, 'audit_events rows cannot be changed');
END;

-- Upgrade: the two shared logins become the users "Admin" and "User". Timestamps are Indian time, RFC 3339.
INSERT INTO users(name, name_key, role, hash, created_at, created_by, from_upgrade)
SELECT 'Admin', 'admin', 'admin', value, strftime('%Y-%m-%dT%H:%M:%S', 'now', '+330 minutes') || '+05:30', 'upgrade', 1
FROM settings WHERE "key" = 'admin_hash' AND value <> '';

INSERT INTO users(name, name_key, role, hash, created_at, created_by, from_upgrade)
SELECT 'User', 'user', 'user', value, strftime('%Y-%m-%dT%H:%M:%S', 'now', '+330 minutes') || '+05:30', 'upgrade', 1
FROM settings WHERE "key" = 'viewer_hash' AND value <> '';
