-- 000015_salon_forms.up.sql
-- Adds support for real-world salon forms (contracts, informed consents, and
-- session tracking sheets) with multi-tenant branding & PostgreSQL FORCE RLS.

-- 1) Optional customer demographic & clinical profile fields used on salon forms.
ALTER TABLE customers
    ADD COLUMN IF NOT EXISTS tc_kimlik_no TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS birth_date   DATE,
    ADD COLUMN IF NOT EXISTS address      TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS occupation   TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS hair_type    TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS skin_concern TEXT NOT NULL DEFAULT '';

-- 2) Tenant branding profile for printable forms (keeps `tenants` read-only for salon_app).
CREATE TABLE IF NOT EXISTS tenant_profiles (
    tenant_id    UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    display_name TEXT NOT NULL DEFAULT '',
    tagline      TEXT NOT NULL DEFAULT '',
    address      TEXT NOT NULL DEFAULT '',
    phone        TEXT NOT NULL DEFAULT '',
    iban         TEXT NOT NULL DEFAULT '',
    court_city   TEXT NOT NULL DEFAULT '',
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE tenant_profiles ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_profiles FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_tenant_profiles ON tenant_profiles;
CREATE POLICY tenant_isolation_tenant_profiles ON tenant_profiles
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

-- 3) Customer digital/printable forms (contracts, consents, and session tracking matrices).
CREATE TABLE IF NOT EXISTS customer_forms (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    customer_id        UUID NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    form_type          TEXT NOT NULL CHECK (form_type IN (
        'installment_contract',
        'general_consent',
        'skincare_risk_consent',
        'epilation_risk_consent',
        'pmu_consent',
        'skincare_tracking',
        'laser_tracking'
    )),
    title              TEXT NOT NULL DEFAULT '',
    status             TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'signed')),
    payload            JSONB NOT NULL DEFAULT '{}'::jsonb,
    handwritten_ack    TEXT NOT NULL DEFAULT '',
    customer_signature TEXT NOT NULL DEFAULT '',
    staff_signature    TEXT NOT NULL DEFAULT '',
    signed_at          TIMESTAMPTZ,
    created_by         UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_customer_forms_tenant_customer
    ON customer_forms (tenant_id, customer_id, created_at DESC);

ALTER TABLE customer_forms ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_forms FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_customer_forms ON customer_forms;
CREATE POLICY tenant_isolation_customer_forms ON customer_forms
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE tenant_profiles TO salon_app;
        GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE customer_forms TO salon_app;
    END IF;
END
$$;
