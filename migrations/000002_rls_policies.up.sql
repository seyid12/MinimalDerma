-- 000002_rls_policies.up.sql
-- PostgreSQL Row-Level Security (RLS) for strict multi-tenant isolation.
-- Every tenant transaction sets: SET LOCAL app.current_tenant_id = '<tenant_uuid>'
-- Controlled internal system operations (login lookup, webhook routing, scheduler)
-- explicitly set: SET LOCAL app.bypass_rls = 'on'

CREATE OR REPLACE FUNCTION app_current_tenant_id() RETURNS UUID AS $$
DECLARE
    val TEXT;
BEGIN
    val := current_setting('app.current_tenant_id', true);
    IF val IS NULL OR val = '' THEN
        RETURN NULL;
    END IF;
    RETURN val::UUID;
EXCEPTION
    WHEN invalid_text_representation THEN
        RETURN NULL;
END;
$$ LANGUAGE plpgsql STABLE;

CREATE OR REPLACE FUNCTION app_rls_bypassed() RETURNS BOOLEAN AS $$
BEGIN
    RETURN current_setting('app.bypass_rls', true) = 'on';
END;
$$ LANGUAGE plpgsql STABLE;

-- Enable & force RLS on all tenant-scoped business tables
ALTER TABLE tenant_whatsapp_configs ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_whatsapp_configs FORCE ROW LEVEL SECURITY;

ALTER TABLE users ENABLE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;

ALTER TABLE customers ENABLE ROW LEVEL SECURITY;
ALTER TABLE customers FORCE ROW LEVEL SECURITY;

ALTER TABLE services ENABLE ROW LEVEL SECURITY;
ALTER TABLE services FORCE ROW LEVEL SECURITY;

ALTER TABLE staff_or_rooms ENABLE ROW LEVEL SECURITY;
ALTER TABLE staff_or_rooms FORCE ROW LEVEL SECURITY;

ALTER TABLE packages ENABLE ROW LEVEL SECURITY;
ALTER TABLE packages FORCE ROW LEVEL SECURITY;

ALTER TABLE appointments ENABLE ROW LEVEL SECURITY;
ALTER TABLE appointments FORCE ROW LEVEL SECURITY;

ALTER TABLE notification_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE notification_logs FORCE ROW LEVEL SECURITY;

-- Policies: allow rows only when tenant_id matches session tenant or explicit system bypass
CREATE POLICY tenant_isolation_tenant_whatsapp_configs ON tenant_whatsapp_configs
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

CREATE POLICY tenant_isolation_users ON users
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

CREATE POLICY tenant_isolation_customers ON customers
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

CREATE POLICY tenant_isolation_services ON services
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

CREATE POLICY tenant_isolation_staff_or_rooms ON staff_or_rooms
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

CREATE POLICY tenant_isolation_packages ON packages
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

CREATE POLICY tenant_isolation_appointments ON appointments
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

CREATE POLICY tenant_isolation_notification_logs ON notification_logs
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());
