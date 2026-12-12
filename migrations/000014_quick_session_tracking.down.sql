-- 000014_quick_session_tracking.down.sql
ALTER TABLE package_events DROP CONSTRAINT IF EXISTS package_events_event_type_check;
ALTER TABLE package_events
    ADD CONSTRAINT package_events_event_type_check
        CHECK (event_type IN ('freeze', 'unfreeze', 'transfer_out', 'transfer_in'));
