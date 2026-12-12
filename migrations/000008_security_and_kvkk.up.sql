-- 000008_security_and_kvkk.up.sql
-- Instant JWT session revocation (users.token_version) and KVKK explicit consent
-- & right-to-be-forgotten audit support (with PostgreSQL RLS).

-- 1. Instant JWT revocation version counter on users
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS token_version INTEGER NOT NULL DEFAULT 1 CHECK (token_version >= 1);

-- 2. KVKK Customer Consent Audit Trail
CREATE TABLE IF NOT EXISTS customer_consents (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    customer_id  UUID NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    consent_type TEXT NOT NULL CHECK (consent_type IN ('kvkk_health_data', 'whatsapp_notifications', 'email_notifications')),
    granted      BOOLEAN NOT NULL,
    ip_address   TEXT NOT NULL DEFAULT '',
    note         TEXT NOT NULL DEFAULT '',
    recorded_by  UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_customer_consents_tenant_cust
    ON customer_consents (tenant_id, customer_id, created_at DESC);

ALTER TABLE customer_consents ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_consents FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_customer_consents ON customer_consents;
CREATE POLICY tenant_isolation_customer_consents ON customer_consents
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());
