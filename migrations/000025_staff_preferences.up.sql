-- 000025_staff_preferences.up.sql
-- Adds optional preferred specialist/staff assignment on customers and packages
-- so salons can honor customer staff requests and pre-select the assigned staff
-- whenever a session is performed.

ALTER TABLE customers
    ADD COLUMN IF NOT EXISTS preferred_staff_name TEXT NOT NULL DEFAULT '';

ALTER TABLE packages
    ADD COLUMN IF NOT EXISTS assigned_staff_name TEXT NOT NULL DEFAULT '';
