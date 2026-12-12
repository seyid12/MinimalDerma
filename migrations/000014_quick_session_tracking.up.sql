-- 000014_quick_session_tracking.up.sql
-- Enables direct 1-click session deduction (`session_used`) in `package_events`
-- for minimalist salons that track customer packages & sessions without full
-- resource/slot appointment scheduling.

ALTER TABLE package_events DROP CONSTRAINT IF EXISTS package_events_event_type_check;
ALTER TABLE package_events
    ADD CONSTRAINT package_events_event_type_check
        CHECK (event_type IN ('freeze', 'unfreeze', 'transfer_out', 'transfer_in', 'session_used'));
