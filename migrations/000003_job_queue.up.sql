-- 000003_job_queue.up.sql
-- PostgreSQL-backed durable job queue using SELECT ... FOR UPDATE SKIP LOCKED
-- Zero external Redis dependency.

CREATE TABLE job_queue (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    job_type        TEXT NOT NULL CHECK (job_type IN ('send_whatsapp_reminder', 'send_email_reminder')),
    payload         JSONB NOT NULL,
    idempotency_key TEXT NOT NULL UNIQUE,
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending', 'processing', 'completed', 'failed', 'dead')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    max_attempts    INTEGER NOT NULL DEFAULT 5 CHECK (max_attempts > 0),
    run_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    locked_at       TIMESTAMPTZ,
    locked_by       TEXT,
    last_error      TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_job_queue_claim ON job_queue (run_at, created_at)
    WHERE status = 'pending';

CREATE INDEX idx_job_queue_stale_locks ON job_queue (locked_at)
    WHERE status = 'processing';

CREATE INDEX idx_job_queue_tenant_status ON job_queue (tenant_id, status);

ALTER TABLE job_queue ENABLE ROW LEVEL SECURITY;
ALTER TABLE job_queue FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation_job_queue ON job_queue
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());
