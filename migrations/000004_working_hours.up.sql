-- 000004_working_hours.up.sql
-- Per-tenant weekly salon working hours (0 = Sunday .. 6 = Saturday)

CREATE TABLE salon_working_hours (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    day_of_week SMALLINT NOT NULL CHECK (day_of_week BETWEEN 0 AND 6),
    open_time   TIME NOT NULL DEFAULT '09:00:00',
    close_time  TIME NOT NULL DEFAULT '19:00:00',
    is_closed   BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_working_hours_tenant_day UNIQUE (tenant_id, day_of_week),
    CONSTRAINT chk_working_hours_order CHECK (is_closed = TRUE OR close_time > open_time)
);

CREATE INDEX idx_working_hours_tenant ON salon_working_hours (tenant_id);

ALTER TABLE salon_working_hours ENABLE ROW LEVEL SECURITY;
ALTER TABLE salon_working_hours FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation_working_hours ON salon_working_hours
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());
