-- 000018_allow_session_event_edit.up.sql
-- Grants tenant-scoped UPDATE (strictly enforced by PostgreSQL FORCE RLS) on
-- package_events so salon staff can fix mistaken session dates or notes.

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        GRANT UPDATE ON TABLE package_events TO salon_app;
    END IF;
END
$$;
