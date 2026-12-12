-- 000012_zones_categories_and_session_notes.up.sql
-- Adds multi-category beauty salon support:
-- 1. Service categories, zone-selection flag, and fixed/per-minute pricing mode (e.g. İğneli Epilasyon).
-- 2. Tenant-scoped `body_zones` catalog with PostgreSQL FORCE RLS.
-- 3. `packages.zone_names` for multi-zone laser epilation packages.
-- 4. `appointments.zone_names`, `duration_override_min`, `actual_minutes`, and `session_notes`
--    for per-session technical/clinical records (joule/shots, serum/acid, pigment code, needle minutes).

ALTER TABLE services
    ADD COLUMN IF NOT EXISTS category TEXT NOT NULL DEFAULT 'laser_epilation',
    ADD COLUMN IF NOT EXISTS supports_zones BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS pricing_mode TEXT NOT NULL DEFAULT 'fixed';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_services_pricing_mode'
    ) THEN
        ALTER TABLE services
            ADD CONSTRAINT chk_services_pricing_mode
            CHECK (pricing_mode IN ('fixed', 'per_minute'));
    END IF;
END
$$;

CREATE TABLE IF NOT EXISTS body_zones (
    id                        UUID          PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id                 UUID          NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name                      TEXT          NOT NULL,
    body_group                TEXT          NOT NULL DEFAULT 'body' CHECK (body_group IN ('face', 'body', 'full')),
    duration_min              INT           NOT NULL DEFAULT 15 CHECK (duration_min > 0),
    price                     NUMERIC(12,2) NOT NULL DEFAULT 0 CHECK (price >= 0),
    recommended_interval_days INT           NOT NULL DEFAULT 42 CHECK (recommended_interval_days >= 0),
    sort_order                INT           NOT NULL DEFAULT 100,
    created_at                TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, name)
);

CREATE INDEX IF NOT EXISTS idx_body_zones_tenant_sort
    ON body_zones (tenant_id, sort_order, name);

ALTER TABLE body_zones ENABLE ROW LEVEL SECURITY;
ALTER TABLE body_zones FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_body_zones ON body_zones;
CREATE POLICY tenant_isolation_body_zones ON body_zones
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

ALTER TABLE packages
    ADD COLUMN IF NOT EXISTS zone_names JSONB NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE appointments
    ADD COLUMN IF NOT EXISTS zone_names JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS duration_override_min INT,
    ADD COLUMN IF NOT EXISTS actual_minutes INT,
    ADD COLUMN IF NOT EXISTS session_notes TEXT;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE body_zones TO salon_app;
    END IF;
END
$$;
