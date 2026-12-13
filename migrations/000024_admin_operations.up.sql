-- 000024_admin_operations.up.sql
-- Narrow SECURITY DEFINER functions for Platform Super Admin operational tasks:
-- - Enriched tenant listing (owner details, phone, packages count)
-- - Tenant edit (name, slug, timezone, primary owner name/email)
-- - Safe full tenant deletion (respecting ON DELETE RESTRICT ordering)
-- - Per-tenant user listing, creation, password reset, status toggle, deletion

CREATE OR REPLACE FUNCTION sys_admin_list_tenants_v2()
RETURNS TABLE(
    id                 UUID,
    name               TEXT,
    slug               TEXT,
    timezone           TEXT,
    is_active          BOOLEAN,
    created_at         TIMESTAMPTZ,
    owner_user_id      UUID,
    owner_full_name    TEXT,
    owner_email        TEXT,
    salon_phone        TEXT,
    users_count        BIGINT,
    customers_count    BIGINT,
    packages_count     BIGINT,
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
        ow.id AS owner_user_id,
        COALESCE(ow.full_name, '')::TEXT AS owner_full_name,
        COALESCE(ow.email, '')::TEXT AS owner_email,
        COALESCE(tp.phone, '')::TEXT AS salon_phone,
        COALESCE(u.cnt, 0)::BIGINT AS users_count,
        COALESCE(c.cnt, 0)::BIGINT AS customers_count,
        COALESCE(p.cnt, 0)::BIGINT AS packages_count,
        COALESCE(a.cnt, 0)::BIGINT AS appointments_count
    FROM tenants t
    LEFT JOIN tenant_profiles tp ON tp.tenant_id = t.id
    LEFT JOIN LATERAL (
        SELECT usr.id, usr.full_name, usr.email
        FROM users usr
        WHERE usr.tenant_id = t.id
        ORDER BY CASE WHEN usr.role = 'salon_owner' THEN 0 ELSE 1 END ASC, usr.created_at ASC
        LIMIT 1
    ) ow ON TRUE
    LEFT JOIN (
        SELECT tenant_id, COUNT(*) AS cnt FROM users GROUP BY tenant_id
    ) u ON u.tenant_id = t.id
    LEFT JOIN (
        SELECT tenant_id, COUNT(*) AS cnt FROM customers GROUP BY tenant_id
    ) c ON c.tenant_id = t.id
    LEFT JOIN (
        SELECT tenant_id, COUNT(*) AS cnt
        FROM packages
        WHERE status NOT IN ('cancelled_settled', 'transferred')
        GROUP BY tenant_id
    ) p ON p.tenant_id = t.id
    LEFT JOIN (
        SELECT tenant_id, COUNT(*) AS cnt FROM appointments GROUP BY tenant_id
    ) a ON a.tenant_id = t.id
    ORDER BY t.created_at DESC;
END;
$$;

CREATE OR REPLACE FUNCTION sys_admin_update_tenant(
    p_tenant_id       UUID,
    p_name            TEXT,
    p_slug            TEXT,
    p_timezone        TEXT,
    p_owner_full_name TEXT,
    p_owner_email     TEXT
) RETURNS BOOLEAN
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_updated  INT;
    v_owner_id UUID;
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    UPDATE tenants
    SET name = p_name,
        slug = p_slug,
        timezone = p_timezone
    WHERE id = p_tenant_id;

    GET DIAGNOSTICS v_updated = ROW_COUNT;
    IF v_updated = 0 THEN
        RETURN FALSE;
    END IF;

    IF COALESCE(TRIM(p_owner_full_name), '') <> '' OR COALESCE(TRIM(p_owner_email), '') <> '' THEN
        SELECT id INTO v_owner_id
        FROM users
        WHERE tenant_id = p_tenant_id
        ORDER BY CASE WHEN role = 'salon_owner' THEN 0 ELSE 1 END ASC, created_at ASC
        LIMIT 1;

        IF v_owner_id IS NOT NULL THEN
            UPDATE users
            SET full_name = CASE WHEN COALESCE(TRIM(p_owner_full_name), '') <> '' THEN TRIM(p_owner_full_name) ELSE full_name END,
                email = CASE WHEN COALESCE(TRIM(p_owner_email), '') <> '' THEN LOWER(TRIM(p_owner_email)) ELSE email END
            WHERE id = v_owner_id AND tenant_id = p_tenant_id;
        END IF;
    END IF;

    RETURN TRUE;
END;
$$;

CREATE OR REPLACE FUNCTION sys_admin_delete_tenant(
    p_tenant_id UUID
) RETURNS BOOLEAN
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_deleted INT;
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    IF NOT EXISTS (SELECT 1 FROM tenants WHERE id = p_tenant_id) THEN
        RETURN FALSE;
    END IF;

    -- Delete child tables in dependency order to satisfy ON DELETE RESTRICT FKs.
    DELETE FROM payment_receipts WHERE tenant_id = p_tenant_id;
    DELETE FROM payment_splits WHERE tenant_id = p_tenant_id;
    DELETE FROM payment_transactions WHERE tenant_id = p_tenant_id;
    DELETE FROM installments WHERE tenant_id = p_tenant_id;
    DELETE FROM receivables WHERE tenant_id = p_tenant_id;
    DELETE FROM package_events WHERE tenant_id = p_tenant_id;
    DELETE FROM appointment_resources WHERE tenant_id = p_tenant_id;
    DELETE FROM appointments WHERE tenant_id = p_tenant_id;
    DELETE FROM packages WHERE tenant_id = p_tenant_id;
    DELETE FROM customer_forms WHERE tenant_id = p_tenant_id;
    DELETE FROM customer_consents WHERE tenant_id = p_tenant_id;
    DELETE FROM customers WHERE tenant_id = p_tenant_id;
    DELETE FROM products WHERE tenant_id = p_tenant_id;
    DELETE FROM services WHERE tenant_id = p_tenant_id;
    DELETE FROM staff_or_rooms WHERE tenant_id = p_tenant_id;

    DELETE FROM tenants WHERE id = p_tenant_id;
    GET DIAGNOSTICS v_deleted = ROW_COUNT;
    RETURN v_deleted > 0;
END;
$$;

CREATE OR REPLACE FUNCTION sys_admin_list_tenant_users(
    p_tenant_id UUID
) RETURNS TABLE(
    id         UUID,
    tenant_id  UUID,
    full_name  TEXT,
    email      TEXT,
    role       TEXT,
    is_active  BOOLEAN,
    created_at TIMESTAMPTZ
)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    RETURN QUERY
    SELECT u.id, u.tenant_id, u.full_name, u.email, u.role, u.is_active, u.created_at
    FROM users u
    WHERE u.tenant_id = p_tenant_id
    ORDER BY CASE WHEN u.role = 'salon_owner' THEN 0 WHEN u.role = 'reception' THEN 1 ELSE 2 END ASC,
             u.created_at ASC;
END;
$$;

CREATE OR REPLACE FUNCTION sys_admin_create_tenant_user(
    p_tenant_id     UUID,
    p_full_name     TEXT,
    p_email         TEXT,
    p_password_hash TEXT,
    p_role          TEXT
) RETURNS UUID
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_user_id UUID;
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    IF NOT EXISTS (SELECT 1 FROM tenants WHERE id = p_tenant_id) THEN
        RETURN NULL;
    END IF;

    INSERT INTO users (tenant_id, full_name, email, password_hash, role, is_active)
    VALUES (p_tenant_id, TRIM(p_full_name), LOWER(TRIM(p_email)), p_password_hash, p_role, TRUE)
    RETURNING id INTO v_user_id;

    RETURN v_user_id;
END;
$$;

CREATE OR REPLACE FUNCTION sys_admin_reset_user_password(
    p_tenant_id     UUID,
    p_user_id       UUID,
    p_password_hash TEXT
) RETURNS BOOLEAN
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_updated INT;
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    UPDATE users
    SET password_hash = p_password_hash,
        token_version = token_version + 1
    WHERE id = p_user_id AND tenant_id = p_tenant_id;

    GET DIAGNOSTICS v_updated = ROW_COUNT;
    RETURN v_updated > 0;
END;
$$;

CREATE OR REPLACE FUNCTION sys_admin_set_user_active(
    p_tenant_id UUID,
    p_user_id   UUID,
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

    UPDATE users
    SET is_active = p_is_active,
        token_version = CASE WHEN NOT p_is_active THEN token_version + 1 ELSE token_version END
    WHERE id = p_user_id AND tenant_id = p_tenant_id;

    GET DIAGNOSTICS v_updated = ROW_COUNT;
    RETURN v_updated > 0;
END;
$$;

CREATE OR REPLACE FUNCTION sys_admin_delete_tenant_user(
    p_tenant_id UUID,
    p_user_id   UUID
) RETURNS BOOLEAN
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_deleted     INT;
    v_role        TEXT;
    v_owner_count INT;
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    SELECT role INTO v_role
    FROM users
    WHERE id = p_user_id AND tenant_id = p_tenant_id;

    IF v_role IS NULL THEN
        RETURN FALSE;
    END IF;

    IF v_role = 'salon_owner' THEN
        SELECT COUNT(*)::INT INTO v_owner_count
        FROM users
        WHERE tenant_id = p_tenant_id AND role = 'salon_owner';
        IF v_owner_count <= 1 THEN
            RAISE EXCEPTION 'cannot_delete_last_owner';
        END IF;
    END IF;

    DELETE FROM users
    WHERE id = p_user_id AND tenant_id = p_tenant_id;

    GET DIAGNOSTICS v_deleted = ROW_COUNT;
    RETURN v_deleted > 0;
END;
$$;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        REVOKE ALL ON FUNCTION sys_admin_list_tenants_v2() FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_admin_update_tenant(UUID, TEXT, TEXT, TEXT, TEXT, TEXT) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_admin_delete_tenant(UUID) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_admin_list_tenant_users(UUID) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_admin_create_tenant_user(UUID, TEXT, TEXT, TEXT, TEXT) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_admin_reset_user_password(UUID, UUID, TEXT) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_admin_set_user_active(UUID, UUID, BOOLEAN) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_admin_delete_tenant_user(UUID, UUID) FROM PUBLIC;

        GRANT EXECUTE ON FUNCTION sys_admin_list_tenants_v2() TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_admin_update_tenant(UUID, TEXT, TEXT, TEXT, TEXT, TEXT) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_admin_delete_tenant(UUID) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_admin_list_tenant_users(UUID) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_admin_create_tenant_user(UUID, TEXT, TEXT, TEXT, TEXT) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_admin_reset_user_password(UUID, UUID, TEXT) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_admin_set_user_active(UUID, UUID, BOOLEAN) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_admin_delete_tenant_user(UUID, UUID) TO salon_app;
    END IF;
END
$$;
