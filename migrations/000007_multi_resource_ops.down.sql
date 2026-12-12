-- 000007_multi_resource_ops.down.sql

DROP POLICY IF EXISTS tenant_isolation_appointment_resources ON appointment_resources;
DROP TABLE IF EXISTS appointment_resources;

ALTER TABLE appointments DROP COLUMN IF EXISTS next_recommended_date;
ALTER TABLE appointments DROP CONSTRAINT IF EXISTS excl_appointments_resource_overlap;
ALTER TABLE appointments
    ADD CONSTRAINT excl_appointments_resource_overlap EXCLUDE USING gist (
        tenant_id WITH =,
        resource_id WITH =,
        tstzrange(start_at, blocked_until, '[)') WITH &&
    ) WHERE (status IN ('pending', 'confirmed'));

ALTER TABLE appointments DROP CONSTRAINT IF EXISTS appointments_status_check;
ALTER TABLE appointments
    ADD CONSTRAINT appointments_status_check
        CHECK (status IN ('pending', 'confirmed', 'completed', 'cancelled', 'no_show'));

ALTER TABLE customers
    DROP COLUMN IF EXISTS blacklist_reason,
    DROP COLUMN IF EXISTS is_blacklisted,
    DROP COLUMN IF EXISTS no_show_count;

ALTER TABLE services
    DROP COLUMN IF EXISTS recommended_interval_days;
