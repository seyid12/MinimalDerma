-- 000006_package_lifecycle.up.sql
-- Free Control Sessions (15-20 day laser touch-up), Package Freeze/Unfreeze,
-- Customer/Service Package Transfers, and Audit Events (with PostgreSQL RLS).

-- 1. Service-level control session configuration (e.g., 15-20 days after laser epilation)
ALTER TABLE services
    ADD COLUMN IF NOT EXISTS control_session_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS control_min_days INTEGER NOT NULL DEFAULT 15 CHECK (control_min_days >= 0),
    ADD COLUMN IF NOT EXISTS control_max_days INTEGER NOT NULL DEFAULT 20 CHECK (control_max_days >= control_min_days);

-- 2. Extend packages status & add freeze / expiry / transfer lineage columns
ALTER TABLE packages DROP CONSTRAINT IF EXISTS packages_status_check;
ALTER TABLE packages
    ADD CONSTRAINT packages_status_check
        CHECK (status IN ('active', 'frozen', 'completed', 'cancelled_settled', 'transferred'));

ALTER TABLE packages
    ADD COLUMN IF NOT EXISTS frozen_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS frozen_until DATE NULL,
    ADD COLUMN IF NOT EXISTS freeze_reason TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS expires_at DATE NULL,
    ADD COLUMN IF NOT EXISTS transferred_from_package_id UUID NULL REFERENCES packages(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_packages_tenant_status ON packages (tenant_id, status);

-- 3. Appointment control session fields & 1-control-per-parent uniqueness guard
ALTER TABLE appointments
    ADD COLUMN IF NOT EXISTS is_control_session BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS parent_appointment_id UUID NULL REFERENCES appointments(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS control_eligible_from DATE NULL,
    ADD COLUMN IF NOT EXISTS control_eligible_until DATE NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_appointments_one_control_per_parent
    ON appointments (tenant_id, parent_appointment_id)
    WHERE parent_appointment_id IS NOT NULL AND status IN ('pending', 'confirmed', 'completed');

-- 4. Package lifecycle audit trail (freeze, unfreeze, transfer)
CREATE TABLE IF NOT EXISTS package_events (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    package_id  UUID NOT NULL REFERENCES packages(id) ON DELETE CASCADE,
    event_type  TEXT NOT NULL CHECK (event_type IN ('freeze', 'unfreeze', 'transfer_out', 'transfer_in')),
    note        TEXT NOT NULL DEFAULT '',
    metadata    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by  UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_package_events_tenant_pkg ON package_events (tenant_id, package_id, created_at DESC);

ALTER TABLE package_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE package_events FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_package_events ON package_events;
CREATE POLICY tenant_isolation_package_events ON package_events
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());
