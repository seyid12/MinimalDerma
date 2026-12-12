-- 000017_payment_receipts.up.sql
-- Stores optional bank transfer / EFT receipt attachments (PNG, JPEG, WebP, PDF)
-- linked 1-to-1 with payment_transactions, protected by PostgreSQL FORCE RLS.

CREATE TABLE IF NOT EXISTS payment_receipts (
    transaction_id UUID PRIMARY KEY REFERENCES payment_transactions(id) ON DELETE CASCADE,
    tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    file_name      TEXT NOT NULL DEFAULT '',
    mime_type      TEXT NOT NULL,
    data_url       TEXT NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_payment_receipts_tenant
    ON payment_receipts (tenant_id, transaction_id);

ALTER TABLE payment_receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_receipts FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_payment_receipts ON payment_receipts;
CREATE POLICY tenant_isolation_payment_receipts ON payment_receipts
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE payment_receipts TO salon_app;
    END IF;
END
$$;
