-- 000028_audit_logs.up.sql
-- Append-only per-tenant Audit Log (İşlem Geçmişi / Denetim Günlüğü) recording who
-- deleted/refunded payments, edited installments/prices, rolled back sessions, etc.
-- Protected by PostgreSQL FORCE ROW LEVEL SECURITY and append-only grants for salon_app.

CREATE TABLE IF NOT EXISTS audit_logs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    actor_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    actor_name    TEXT NOT NULL DEFAULT '',
    actor_role    TEXT NOT NULL DEFAULT '',
    action        TEXT NOT NULL,
    entity_type   TEXT NOT NULL,
    entity_id     TEXT NOT NULL DEFAULT '',
    severity      TEXT NOT NULL DEFAULT 'normal' CHECK (severity IN ('normal', 'critical')),
    summary       TEXT NOT NULL DEFAULT '',
    metadata      JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_tenant_created
    ON audit_logs (tenant_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_tenant_entity
    ON audit_logs (tenant_id, entity_type, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_tenant_severity
    ON audit_logs (tenant_id, severity, created_at DESC);

ALTER TABLE audit_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_logs FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_audit_logs ON audit_logs;
CREATE POLICY tenant_isolation_audit_logs ON audit_logs
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        REVOKE ALL ON TABLE audit_logs FROM salon_app;
        GRANT SELECT, INSERT ON TABLE audit_logs TO salon_app;
    END IF;
END
$$;
