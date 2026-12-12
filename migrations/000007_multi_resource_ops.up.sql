-- 000007_multi_resource_ops.up.sql
-- Multi-Resource Locking (Specialist + Laser Device + Room),
-- in_progress ("Geldi / İşlemde") status, No-Show Blacklist Tracking,
-- and Smart Next-Session Interval Suggestions (with PostgreSQL RLS).

-- 1. Services: recommended repeat interval in days (e.g., Face 28d = 4w, Body 42-56d = 6-8w)
ALTER TABLE services
    ADD COLUMN IF NOT EXISTS recommended_interval_days INTEGER NOT NULL DEFAULT 0
        CHECK (recommended_interval_days >= 0);

-- 2. Customers: No-Show counter and blacklist warning flags
ALTER TABLE customers
    ADD COLUMN IF NOT EXISTS no_show_count INTEGER NOT NULL DEFAULT 0 CHECK (no_show_count >= 0),
    ADD COLUMN IF NOT EXISTS is_blacklisted BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS blacklist_reason TEXT NOT NULL DEFAULT '';

-- Backfill existing no_show counts per customer
UPDATE customers c
SET no_show_count = sub.cnt,
    is_blacklisted = CASE WHEN sub.cnt >= 2 THEN TRUE ELSE c.is_blacklisted END,
    blacklist_reason = CASE WHEN sub.cnt >= 2 AND c.blacklist_reason = '' THEN 'Otomatik uyarı: 2+ randevuya gelmedi (No-Show)' ELSE c.blacklist_reason END
FROM (
    SELECT customer_id, COUNT(*)::int AS cnt
    FROM appointments
    WHERE status = 'no_show'
    GROUP BY customer_id
) sub
WHERE c.id = sub.customer_id;

-- 3. Appointments: add 'in_progress' status & smart next_recommended_date
ALTER TABLE appointments DROP CONSTRAINT IF EXISTS appointments_status_check;
ALTER TABLE appointments
    ADD CONSTRAINT appointments_status_check
        CHECK (status IN ('pending', 'confirmed', 'in_progress', 'completed', 'cancelled', 'no_show'));

-- Update primary exclusion constraint to also protect in_progress appointments
ALTER TABLE appointments DROP CONSTRAINT IF EXISTS excl_appointments_resource_overlap;
ALTER TABLE appointments
    ADD CONSTRAINT excl_appointments_resource_overlap EXCLUDE USING gist (
        tenant_id WITH =,
        resource_id WITH =,
        tstzrange(start_at, blocked_until, '[)') WITH &&
    ) WHERE (status IN ('pending', 'confirmed', 'in_progress'));

ALTER TABLE appointments
    ADD COLUMN IF NOT EXISTS next_recommended_date DATE NULL;

-- 4. Multi-Resource Allocation Table (Specialist + Device + Room simultaneous GiST lock)
CREATE TABLE IF NOT EXISTS appointment_resources (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    appointment_id UUID NOT NULL REFERENCES appointments(id) ON DELETE CASCADE,
    resource_id    UUID NOT NULL REFERENCES staff_or_rooms(id) ON DELETE RESTRICT,
    start_at       TIMESTAMPTZ NOT NULL,
    blocked_until  TIMESTAMPTZ NOT NULL,
    is_active      BOOLEAN NOT NULL DEFAULT TRUE,
    CONSTRAINT uq_appointment_resource UNIQUE (appointment_id, resource_id),
    CONSTRAINT chk_appt_res_time_order CHECK (blocked_until > start_at),
    -- Guarantees ZERO double-booking on EVERY assigned specialist, laser device, and room
    CONSTRAINT excl_appointment_resources_overlap EXCLUDE USING gist (
        tenant_id WITH =,
        resource_id WITH =,
        tstzrange(start_at, blocked_until, '[)') WITH &&
    ) WHERE (is_active = TRUE)
);

CREATE INDEX IF NOT EXISTS idx_appointment_resources_tenant_res ON appointment_resources (tenant_id, resource_id, start_at)
    WHERE is_active = TRUE;
CREATE INDEX IF NOT EXISTS idx_appointment_resources_appt ON appointment_resources (appointment_id);

-- Backfill existing appointments into appointment_resources
INSERT INTO appointment_resources (tenant_id, appointment_id, resource_id, start_at, blocked_until, is_active)
SELECT tenant_id, id, resource_id, start_at, blocked_until, (status IN ('pending', 'confirmed', 'in_progress'))
FROM appointments
ON CONFLICT (appointment_id, resource_id) DO NOTHING;

-- Enable & Force PostgreSQL RLS on appointment_resources
ALTER TABLE appointment_resources ENABLE ROW LEVEL SECURITY;
ALTER TABLE appointment_resources FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_appointment_resources ON appointment_resources;
CREATE POLICY tenant_isolation_appointment_resources ON appointment_resources
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());
