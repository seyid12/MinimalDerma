-- 000002_rls_policies.down.sql

DROP POLICY IF EXISTS tenant_isolation_notification_logs ON notification_logs;
DROP POLICY IF EXISTS tenant_isolation_appointments ON appointments;
DROP POLICY IF EXISTS tenant_isolation_packages ON packages;
DROP POLICY IF EXISTS tenant_isolation_staff_or_rooms ON staff_or_rooms;
DROP POLICY IF EXISTS tenant_isolation_services ON services;
DROP POLICY IF EXISTS tenant_isolation_customers ON customers;
DROP POLICY IF EXISTS tenant_isolation_users ON users;
DROP POLICY IF EXISTS tenant_isolation_tenant_whatsapp_configs ON tenant_whatsapp_configs;

ALTER TABLE notification_logs DISABLE ROW LEVEL SECURITY;
ALTER TABLE appointments DISABLE ROW LEVEL SECURITY;
ALTER TABLE packages DISABLE ROW LEVEL SECURITY;
ALTER TABLE staff_or_rooms DISABLE ROW LEVEL SECURITY;
ALTER TABLE services DISABLE ROW LEVEL SECURITY;
ALTER TABLE customers DISABLE ROW LEVEL SECURITY;
ALTER TABLE users DISABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_whatsapp_configs DISABLE ROW LEVEL SECURITY;

DROP FUNCTION IF EXISTS app_rls_bypassed();
DROP FUNCTION IF EXISTS app_current_tenant_id();
