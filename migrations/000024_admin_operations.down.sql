-- 000024_admin_operations.down.sql
DROP FUNCTION IF EXISTS sys_admin_delete_tenant_user(UUID, UUID);
DROP FUNCTION IF EXISTS sys_admin_set_user_active(UUID, UUID, BOOLEAN);
DROP FUNCTION IF EXISTS sys_admin_reset_user_password(UUID, UUID, TEXT);
DROP FUNCTION IF EXISTS sys_admin_create_tenant_user(UUID, TEXT, TEXT, TEXT, TEXT);
DROP FUNCTION IF EXISTS sys_admin_list_tenant_users(UUID);
DROP FUNCTION IF EXISTS sys_admin_delete_tenant(UUID);
DROP FUNCTION IF EXISTS sys_admin_update_tenant(UUID, TEXT, TEXT, TEXT, TEXT, TEXT);
DROP FUNCTION IF EXISTS sys_admin_list_tenants_v2();
