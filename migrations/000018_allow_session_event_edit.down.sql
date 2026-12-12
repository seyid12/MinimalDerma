-- 000018_allow_session_event_edit.down.sql
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        REVOKE UPDATE ON TABLE package_events FROM salon_app;
    END IF;
END
$$;
