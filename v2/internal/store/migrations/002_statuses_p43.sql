-- 002_statuses_p43.sql: retire the deletion hold, COPY_ONLY and the retired-year watch (P43, P13);
-- rename LOCKED_FILES to SKIPPED_FILES (ARCHITECTURE s13).

-- Statuses. A COPY_ONLY row copied files but applied no deletions: it is PARTIAL, reason errors, with
-- the fault code the classifier gives PARTIAL errors (AAM-RUN-02) instead of the removed AAM-DEL-01.
UPDATE runs SET status = 'SKIPPED_FILES' WHERE status = 'LOCKED_FILES';
UPDATE runs SET status = 'PARTIAL', status_reason = 'errors', fault_code = 'AAM-RUN-02' WHERE status = 'COPY_ONLY';

-- allow_deletes decisions can no longer be used or expired by the program.
UPDATE decisions SET state = 'CANCELLED' WHERE kind = 'allow_deletes' AND state = 'OPEN';

-- Open incidents of removed mechanisms would never close (their close paths and prompts are gone)
-- and would keep sending reminders: close them now, without a mail.
UPDATE incidents
SET closed_at = strftime('%Y-%m-%dT%H:%M:%S', 'now', '+330 minutes') || '+05:30',
    close_note = 'retired_mechanism',
    held_until = NULL
WHERE closed_at IS NULL
  AND (class IN ('copy_only', 'retired_changed')
       OR (class = 'blocked' AND guard = 'BACKSTOP')
       OR fault_code IN ('AAM-DEL-01', 'AAM-DEL-02', 'AAM-DEL-03', 'AAM-FY-02'));

-- An older program would write LOCKED_FILES and COPY_ONLY rows into this database again, and
-- migration 002 would not run a second time to fix them, so older programs must refuse it.
INSERT OR REPLACE INTO settings("key", value) VALUES('min_reader_version', '2');
