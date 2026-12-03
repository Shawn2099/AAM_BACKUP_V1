-- 004_incident_claim.sql: a process claims an incident before mailing it, so the service and the watchdog
-- never mail the same incident twice (ARCHITECTURE s14 A3; review 2026-12-03 finding C).
--
-- sending_until is set by an atomic UPDATE that succeeds only while no other live claim exists and the
-- incident is still in the state the sender read. It is cleared when the send ends. A claim left behind by
-- a process that died expires at sending_until, so the mail becomes sendable again.
ALTER TABLE incidents ADD COLUMN sending_until TEXT;
