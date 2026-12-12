-- 000011_platform_admin.down.sql
DROP FUNCTION IF EXISTS sys_admin_set_tenant_active(UUID, BOOLEAN);
DROP FUNCTION IF EXISTS sys_admin_list_tenants();
