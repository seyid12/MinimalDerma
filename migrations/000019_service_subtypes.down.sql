-- 000019_service_subtypes.down.sql
ALTER TABLE packages DROP COLUMN IF EXISTS sub_type;
ALTER TABLE services DROP COLUMN IF EXISTS sub_types;
