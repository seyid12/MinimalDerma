-- 000027_next_session_schedule.up.sql
-- Adds optional upcoming session date, time, and note on packages for the
-- "Girilecek Seanslar" (Upcoming Sessions) workspace.

ALTER TABLE packages
    ADD COLUMN IF NOT EXISTS next_session_date DATE,
    ADD COLUMN IF NOT EXISTS next_session_time TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS next_session_note TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_packages_upcoming_session
    ON packages (tenant_id, status, next_session_date)
    WHERE remaining_sessions > 0;
