-- 000013_combo_services_and_resource_matrix.up.sql
-- 1. Service <-> Resource capability matrix (`service_resources`) with FORCE RLS so
--    services can restrict eligible devices, rooms, and specialists (opt-in: empty = all allowed).
-- 2. Combo (multi-service) appointment fields on `appointments`:
--    `extra_service_ids`, `extra_service_names`, and `total_list_price`.

CREATE TABLE IF NOT EXISTS service_resources (
    tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    service_id  UUID NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    resource_id UUID NOT NULL REFERENCES staff_or_rooms(id) ON DELETE CASCADE,
    PRIMARY KEY (tenant_id, service_id, resource_id)
);

CREATE INDEX IF NOT EXISTS idx_service_resources_service
    ON service_resources (tenant_id, service_id);

ALTER TABLE service_resources ENABLE ROW LEVEL SECURITY;
ALTER TABLE service_resources FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_service_resources ON service_resources;
CREATE POLICY tenant_isolation_service_resources ON service_resources
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

ALTER TABLE appointments
    ADD COLUMN IF NOT EXISTS extra_service_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS extra_service_names JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS total_list_price NUMERIC(12,2);

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE service_resources TO salon_app;
    END IF;
END
$$;
