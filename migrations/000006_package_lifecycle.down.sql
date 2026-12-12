-- 000006_package_lifecycle.down.sql

DROP POLICY IF EXISTS tenant_isolation_package_events ON package_events;
DROP TABLE IF EXISTS package_events;

DROP INDEX IF EXISTS uq_appointments_one_control_per_parent;
ALTER TABLE appointments
    DROP COLUMN IF EXISTS control_eligible_until,
    DROP COLUMN IF EXISTS control_eligible_from,
    DROP COLUMN IF EXISTS parent_appointment_id,
    DROP COLUMN IF EXISTS is_control_session;

DROP INDEX IF EXISTS idx_packages_tenant_status;
ALTER TABLE packages
    DROP COLUMN IF EXISTS transferred_from_package_id,
    DROP COLUMN IF EXISTS expires_at,
    DROP COLUMN IF EXISTS freeze_reason,
    DROP COLUMN IF EXISTS frozen_until,
    DROP COLUMN IF EXISTS frozen_at;

ALTER TABLE packages DROP CONSTRAINT IF EXISTS packages_status_check;
ALTER TABLE packages
    ADD CONSTRAINT packages_status_check
        CHECK (status IN ('active', 'completed', 'cancelled_settled'));

ALTER TABLE services
    DROP COLUMN IF EXISTS control_max_days,
    DROP COLUMN IF EXISTS control_min_days,
    DROP COLUMN IF EXISTS control_session_enabled;
