-- 000009_db_security_hardening.down.sql
DROP FUNCTION IF EXISTS sys_job_queue_status_counts();
DROP FUNCTION IF EXISTS sys_schedule_due_reminders(TEXT, INT);
DROP FUNCTION IF EXISTS sys_recover_stale_jobs(TIMESTAMPTZ);
DROP FUNCTION IF EXISTS sys_fail_job(UUID, BOOLEAN, TIMESTAMPTZ, TEXT);
DROP FUNCTION IF EXISTS sys_complete_job(UUID);
DROP FUNCTION IF EXISTS sys_claim_next_job(TEXT);
DROP FUNCTION IF EXISTS sys_resolve_tenant_by_phone_id(TEXT);
DROP FUNCTION IF EXISTS sys_lookup_login(TEXT, TEXT);
DROP FUNCTION IF EXISTS sys_register_tenant(TEXT, TEXT, TEXT, TEXT, TEXT, TEXT);

DROP POLICY IF EXISTS tenant_isolation_tenants ON tenants;
ALTER TABLE tenants DISABLE ROW LEVEL SECURITY;

CREATE OR REPLACE FUNCTION app_rls_bypassed() RETURNS BOOLEAN AS $$
BEGIN
    RETURN current_setting('app.bypass_rls', true) = 'on';
END;
$$ LANGUAGE plpgsql STABLE;
