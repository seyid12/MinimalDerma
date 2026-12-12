-- 000011_platform_admin.up.sql
-- Narrow SECURITY DEFINER functions for the Platform Super Admin panel:
-- 1. List all salon tenants with basic operational counts.
-- 2. Suspend or reactivate a salon tenant (immediately revoking all active user
--    sessions when suspended by bumping token_version).

CREATE OR REPLACE FUNCTION sys_admin_list_tenants()
RETURNS TABLE(
    id                 UUID,
    name               TEXT,
    slug               TEXT,
    timezone           TEXT,
    is_active          BOOLEAN,
    created_at         TIMESTAMPTZ,
    users_count        BIGINT,
    customers_count    BIGINT,
    appointments_count BIGINT
)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    RETURN QUERY
    SELECT
        t.id,
        t.name,
        t.slug,
        t.timezone,
        t.is_active,
        t.created_at,
        COALESCE(u.cnt, 0)::BIGINT AS users_count,
        COALESCE(c.cnt, 0)::BIGINT AS customers_count,
        COALESCE(a.cnt, 0)::BIGINT AS appointments_count
    FROM tenants t
    LEFT JOIN (
        SELECT tenant_id, COUNT(*) AS cnt FROM users GROUP BY tenant_id
    ) u ON u.tenant_id = t.id
    LEFT JOIN (
        SELECT tenant_id, COUNT(*) AS cnt FROM customers GROUP BY tenant_id
    ) c ON c.tenant_id = t.id
    LEFT JOIN (
        SELECT tenant_id, COUNT(*) AS cnt FROM appointments GROUP BY tenant_id
    ) a ON a.tenant_id = t.id
    ORDER BY t.created_at DESC;
END;
$$;

CREATE OR REPLACE FUNCTION sys_admin_set_tenant_active(
    p_tenant_id UUID,
    p_is_active BOOLEAN
) RETURNS BOOLEAN
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_updated INT;
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    UPDATE tenants
    SET is_active = p_is_active
    WHERE id = p_tenant_id;

    GET DIAGNOSTICS v_updated = ROW_COUNT;
    IF v_updated = 0 THEN
        RETURN FALSE;
    END IF;

    -- Immediately evict all active JWT sessions for the tenant when suspended.
    IF NOT p_is_active THEN
        UPDATE users
        SET token_version = token_version + 1
        WHERE tenant_id = p_tenant_id;
    END IF;

    RETURN TRUE;
END;
$$;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        REVOKE ALL ON FUNCTION sys_admin_list_tenants() FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_admin_set_tenant_active(UUID, BOOLEAN) FROM PUBLIC;
        GRANT EXECUTE ON FUNCTION sys_admin_list_tenants() TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_admin_set_tenant_active(UUID, BOOLEAN) TO salon_app;
    END IF;
END
$$;
