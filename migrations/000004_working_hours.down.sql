-- 000004_working_hours.down.sql

DROP POLICY IF EXISTS tenant_isolation_working_hours ON salon_working_hours;
ALTER TABLE salon_working_hours DISABLE ROW LEVEL SECURITY;
DROP TABLE IF EXISTS salon_working_hours;
