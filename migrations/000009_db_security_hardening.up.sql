-- 000009_db_security_hardening.up.sql
-- Defense-in-depth PostgreSQL security hardening:
-- 1. Prevents the runtime 'salon_app' role from self-enabling app.bypass_rls.
-- 2. Enables & forces Row-Level Security on the tenants table.
-- 3. Replaces ad-hoc cross-tenant bypass queries with narrow SECURITY DEFINER
--    system functions (pinned search_path = public, pg_temp).
-- 4. Enforces least-privilege table grants: revokes schema_migrations access
--    and makes financial/audit tables strictly append-only for salon_app.

-- 1) Harden app_rls_bypassed() so runtime role 'salon_app' can NEVER bypass RLS
--    even if a session executes `SET app.bypass_rls = 'on'`.
CREATE OR REPLACE FUNCTION app_rls_bypassed() RETURNS BOOLEAN AS $$
BEGIN
    RETURN current_user <> 'salon_app' AND current_setting('app.bypass_rls', true) = 'on';
END;
$$ LANGUAGE plpgsql STABLE;

-- 2) Enforce RLS on tenants table as well.
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenants FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_tenants ON tenants;
CREATE POLICY tenant_isolation_tenants ON tenants
    USING (id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (id = app_current_tenant_id() OR app_rls_bypassed());

-- 3) Narrow SECURITY DEFINER system functions for controlled cross-tenant flows.
CREATE OR REPLACE FUNCTION sys_register_tenant(
    p_name TEXT,
    p_slug TEXT,
    p_timezone TEXT,
    p_owner_name TEXT,
    p_owner_email TEXT,
    p_password_hash TEXT
) RETURNS TABLE(tenant_id UUID, user_id UUID)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_tenant_id UUID;
    v_user_id   UUID;
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    INSERT INTO tenants (name, slug, timezone)
    VALUES (p_name, p_slug, p_timezone)
    RETURNING id INTO v_tenant_id;

    INSERT INTO users (tenant_id, full_name, email, password_hash, role)
    VALUES (v_tenant_id, p_owner_name, p_owner_email, p_password_hash, 'salon_owner')
    RETURNING id INTO v_user_id;

    RETURN QUERY SELECT v_tenant_id, v_user_id;
END;
$$;

CREATE OR REPLACE FUNCTION sys_lookup_login(
    p_slug TEXT,
    p_email TEXT
) RETURNS TABLE(
    user_id UUID,
    tenant_id UUID,
    full_name TEXT,
    email TEXT,
    password_hash TEXT,
    role TEXT,
    is_active BOOLEAN,
    token_version INT,
    tenant_active BOOLEAN
)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    RETURN QUERY
    SELECT u.id, u.tenant_id, u.full_name, u.email, u.password_hash,
           u.role, u.is_active, u.token_version, t.is_active
    FROM users u
    JOIN tenants t ON t.id = u.tenant_id
    WHERE t.slug = p_slug AND LOWER(u.email) = LOWER(p_email);
END;
$$;

CREATE OR REPLACE FUNCTION sys_resolve_tenant_by_phone_id(
    p_phone_number_id TEXT
) RETURNS UUID
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_tenant_id UUID;
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    SELECT c.tenant_id
    INTO v_tenant_id
    FROM tenant_whatsapp_configs c
    JOIN tenants t ON t.id = c.tenant_id
    WHERE c.phone_number_id = p_phone_number_id
      AND t.is_active = TRUE
    LIMIT 1;

    RETURN v_tenant_id;
END;
$$;

CREATE OR REPLACE FUNCTION sys_claim_next_job(
    p_worker_id TEXT
) RETURNS TABLE(
    id UUID,
    tenant_id UUID,
    job_type TEXT,
    payload JSONB,
    idempotency_key TEXT,
    attempts INT,
    max_attempts INT
)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    RETURN QUERY
    WITH next_job AS (
        SELECT jq.id
        FROM job_queue jq
        WHERE jq.status = 'pending' AND jq.run_at <= NOW()
        ORDER BY jq.run_at ASC, jq.created_at ASC
        LIMIT 1
        FOR UPDATE SKIP LOCKED
    )
    UPDATE job_queue q
    SET status = 'processing',
        attempts = q.attempts + 1,
        locked_at = NOW(),
        locked_by = p_worker_id,
        updated_at = NOW()
    FROM next_job
    WHERE q.id = next_job.id
    RETURNING q.id, q.tenant_id, q.job_type, q.payload, q.idempotency_key, q.attempts, q.max_attempts;
END;
$$;

CREATE OR REPLACE FUNCTION sys_complete_job(p_job_id UUID) RETURNS VOID
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    UPDATE job_queue
    SET status = 'completed',
        locked_at = NULL,
        locked_by = NULL,
        updated_at = NOW()
    WHERE id = p_job_id;
END;
$$;

CREATE OR REPLACE FUNCTION sys_fail_job(
    p_job_id UUID,
    p_permanent BOOLEAN,
    p_next_run TIMESTAMPTZ,
    p_err_msg TEXT
) RETURNS VOID
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    IF p_permanent THEN
        UPDATE job_queue
        SET status = 'dead',
            last_error = p_err_msg,
            locked_at = NULL,
            locked_by = NULL,
            updated_at = NOW()
        WHERE id = p_job_id;
    ELSE
        UPDATE job_queue
        SET status = 'pending',
            run_at = p_next_run,
            last_error = p_err_msg,
            locked_at = NULL,
            locked_by = NULL,
            updated_at = NOW()
        WHERE id = p_job_id;
    END IF;
END;
$$;

CREATE OR REPLACE FUNCTION sys_recover_stale_jobs(p_cutoff TIMESTAMPTZ) RETURNS BIGINT
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_count BIGINT;
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    UPDATE job_queue
    SET status = CASE WHEN attempts >= max_attempts THEN 'dead' ELSE 'pending' END,
        last_error = COALESCE(last_error, 'recovered stale worker lock'),
        locked_at = NULL,
        locked_by = NULL,
        updated_at = NOW()
    WHERE status = 'processing' AND locked_at < p_cutoff;

    GET DIAGNOSTICS v_count = ROW_COUNT;
    RETURN v_count;
END;
$$;

CREATE OR REPLACE FUNCTION sys_schedule_due_reminders(
    p_kind TEXT,
    p_limit INT DEFAULT 200
) RETURNS INT
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_rec       RECORD;
    v_idem_key  TEXT;
    v_count     INT := 0;
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    IF p_kind = 'reminder_24h' THEN
        FOR v_rec IN
            SELECT a.id, a.tenant_id
            FROM appointments a
            JOIN tenants t ON t.id = a.tenant_id
            WHERE t.is_active = TRUE
              AND a.status IN ('pending', 'confirmed')
              AND a.reminder_24h_sent = FALSE
              AND a.start_at > NOW() + INTERVAL '2 hours'
              AND a.start_at <= NOW() + INTERVAL '24 hours 5 minutes'
            ORDER BY a.start_at ASC
            LIMIT GREATEST(p_limit, 1)
            FOR UPDATE OF a SKIP LOCKED
        LOOP
            UPDATE appointments SET reminder_24h_sent = TRUE
            WHERE id = v_rec.id AND tenant_id = v_rec.tenant_id;

            v_idem_key := 'apt:' || v_rec.id::text || ':reminder_24h:whatsapp';
            INSERT INTO notification_logs (tenant_id, appointment_id, channel, idempotency_key, status)
            VALUES (v_rec.tenant_id, v_rec.id, 'whatsapp', v_idem_key, 'queued')
            ON CONFLICT (idempotency_key) DO NOTHING;

            INSERT INTO job_queue (tenant_id, job_type, payload, idempotency_key, run_at)
            VALUES (
                v_rec.tenant_id,
                'send_whatsapp_reminder',
                jsonb_build_object('appointment_id', v_rec.id, 'reminder_kind', 'reminder_24h'),
                v_idem_key,
                NOW()
            )
            ON CONFLICT (idempotency_key) DO NOTHING;

            v_count := v_count + 1;
        END LOOP;
    ELSIF p_kind = 'reminder_2h' THEN
        FOR v_rec IN
            SELECT a.id, a.tenant_id
            FROM appointments a
            JOIN tenants t ON t.id = a.tenant_id
            WHERE t.is_active = TRUE
              AND a.status IN ('pending', 'confirmed')
              AND a.reminder_2h_sent = FALSE
              AND a.start_at > NOW()
              AND a.start_at <= NOW() + INTERVAL '2 hours 5 minutes'
            ORDER BY a.start_at ASC
            LIMIT GREATEST(p_limit, 1)
            FOR UPDATE OF a SKIP LOCKED
        LOOP
            UPDATE appointments SET reminder_2h_sent = TRUE
            WHERE id = v_rec.id AND tenant_id = v_rec.tenant_id;

            v_idem_key := 'apt:' || v_rec.id::text || ':reminder_2h:whatsapp';
            INSERT INTO notification_logs (tenant_id, appointment_id, channel, idempotency_key, status)
            VALUES (v_rec.tenant_id, v_rec.id, 'whatsapp', v_idem_key, 'queued')
            ON CONFLICT (idempotency_key) DO NOTHING;

            INSERT INTO job_queue (tenant_id, job_type, payload, idempotency_key, run_at)
            VALUES (
                v_rec.tenant_id,
                'send_whatsapp_reminder',
                jsonb_build_object('appointment_id', v_rec.id, 'reminder_kind', 'reminder_2h'),
                v_idem_key,
                NOW()
            )
            ON CONFLICT (idempotency_key) DO NOTHING;

            v_count := v_count + 1;
        END LOOP;
    ELSE
        RAISE EXCEPTION 'unsupported reminder kind: %', p_kind;
    END IF;

    RETURN v_count;
END;
$$;

CREATE OR REPLACE FUNCTION sys_job_queue_status_counts()
RETURNS TABLE(status TEXT, cnt BIGINT)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
    PERFORM set_config('app.bypass_rls', 'on', true);

    RETURN QUERY
    SELECT jq.status, COUNT(*)::BIGINT
    FROM job_queue jq
    GROUP BY jq.status;
END;
$$;

-- 4) Enforce least-privilege table & function grants for 'salon_app'.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        -- Protect migration history table from runtime role tampering.
        IF to_regclass('public.schema_migrations') IS NOT NULL THEN
            REVOKE ALL ON TABLE schema_migrations FROM salon_app;
        END IF;

        -- Enforce append-only semantics on financial ledger & audit/KVKK tables.
        REVOKE UPDATE, DELETE ON TABLE payment_transactions FROM salon_app;
        REVOKE UPDATE, DELETE ON TABLE payment_splits FROM salon_app;
        REVOKE UPDATE, DELETE ON TABLE package_events FROM salon_app;
        REVOKE UPDATE, DELETE ON TABLE customer_consents FROM salon_app;

        -- Tenant provisioning goes strictly through sys_register_tenant().
        REVOKE INSERT, UPDATE, DELETE ON TABLE tenants FROM salon_app;
        GRANT SELECT ON TABLE tenants TO salon_app;

        -- Restrict EXECUTE on SECURITY DEFINER system functions to salon_app only (revoke PUBLIC).
        REVOKE ALL ON FUNCTION sys_register_tenant(TEXT, TEXT, TEXT, TEXT, TEXT, TEXT) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_lookup_login(TEXT, TEXT) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_resolve_tenant_by_phone_id(TEXT) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_claim_next_job(TEXT) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_complete_job(UUID) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_fail_job(UUID, BOOLEAN, TIMESTAMPTZ, TEXT) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_recover_stale_jobs(TIMESTAMPTZ) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_schedule_due_reminders(TEXT, INT) FROM PUBLIC;
        REVOKE ALL ON FUNCTION sys_job_queue_status_counts() FROM PUBLIC;

        GRANT EXECUTE ON FUNCTION sys_register_tenant(TEXT, TEXT, TEXT, TEXT, TEXT, TEXT) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_lookup_login(TEXT, TEXT) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_resolve_tenant_by_phone_id(TEXT) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_claim_next_job(TEXT) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_complete_job(UUID) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_fail_job(UUID, BOOLEAN, TIMESTAMPTZ, TEXT) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_recover_stale_jobs(TIMESTAMPTZ) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_schedule_due_reminders(TEXT, INT) TO salon_app;
        GRANT EXECUTE ON FUNCTION sys_job_queue_status_counts() TO salon_app;
    END IF;
END
$$;
