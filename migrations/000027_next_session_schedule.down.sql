-- 000027_next_session_schedule.down.sql
DROP INDEX IF EXISTS idx_packages_upcoming_session;

ALTER TABLE packages
    DROP COLUMN IF EXISTS next_session_note,
    DROP COLUMN IF EXISTS next_session_time,
    DROP COLUMN IF EXISTS next_session_date;
