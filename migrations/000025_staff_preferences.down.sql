-- 000025_staff_preferences.down.sql
ALTER TABLE packages DROP COLUMN IF EXISTS assigned_staff_name;
ALTER TABLE customers DROP COLUMN IF EXISTS preferred_staff_name;
