-- 000012_zones_categories_and_session_notes.down.sql
ALTER TABLE appointments
    DROP COLUMN IF EXISTS session_notes,
    DROP COLUMN IF EXISTS actual_minutes,
    DROP COLUMN IF EXISTS duration_override_min,
    DROP COLUMN IF EXISTS zone_names;

ALTER TABLE packages
    DROP COLUMN IF EXISTS zone_names;

DROP TABLE IF EXISTS body_zones;

ALTER TABLE services
    DROP CONSTRAINT IF EXISTS chk_services_pricing_mode,
    DROP COLUMN IF EXISTS pricing_mode,
    DROP COLUMN IF EXISTS supports_zones,
    DROP COLUMN IF EXISTS category;
