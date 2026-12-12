-- 000015_salon_forms.down.sql
DROP TABLE IF EXISTS customer_forms;
DROP TABLE IF EXISTS tenant_profiles;

ALTER TABLE customers
    DROP COLUMN IF EXISTS skin_concern,
    DROP COLUMN IF EXISTS hair_type,
    DROP COLUMN IF EXISTS occupation,
    DROP COLUMN IF EXISTS address,
    DROP COLUMN IF EXISTS birth_date,
    DROP COLUMN IF EXISTS tc_kimlik_no;
