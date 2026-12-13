-- 000022_products.up.sql
-- Lightweight retail product catalog for beauty salons (skincare creams, serums, aftercare, etc.).
-- Protected by strict PostgreSQL FORCE ROW LEVEL SECURITY.

CREATE TABLE IF NOT EXISTS products (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    default_price NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (default_price >= 0),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_products_tenant_name_lower
    ON products (tenant_id, LOWER(name));

CREATE INDEX IF NOT EXISTS idx_products_tenant_created
    ON products (tenant_id, created_at DESC);

ALTER TABLE products ENABLE ROW LEVEL SECURITY;
ALTER TABLE products FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_products ON products;
CREATE POLICY tenant_isolation_products ON products
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE products TO salon_app;
    END IF;
END
$$;
