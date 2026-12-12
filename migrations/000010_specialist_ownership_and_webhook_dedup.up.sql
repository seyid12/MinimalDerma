-- 000010_specialist_ownership_and_webhook_dedup.up.sql
-- 1. Links bookable specialist resources to staff user accounts (`staff_or_rooms.user_id`)
--    so specialist accounts can only update status on appointments assigned to themselves.
-- 2. Adds append-only `webhook_processed_events` table with RLS to prevent replay/duplicate
--    processing of inbound WhatsApp webhook message IDs (`wamid`).

ALTER TABLE staff_or_rooms
    ADD COLUMN IF NOT EXISTS user_id UUID REFERENCES users(id) ON DELETE SET NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_staff_or_rooms_tenant_user
    ON staff_or_rooms (tenant_id, user_id)
    WHERE user_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS webhook_processed_events (
    tenant_id   UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    event_id    TEXT        NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, event_id)
);

CREATE INDEX IF NOT EXISTS idx_webhook_processed_events_received
    ON webhook_processed_events (received_at);

ALTER TABLE webhook_processed_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE webhook_processed_events FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_webhook_processed_events ON webhook_processed_events;
CREATE POLICY tenant_isolation_webhook_processed_events ON webhook_processed_events
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        GRANT SELECT, INSERT ON TABLE webhook_processed_events TO salon_app;
        REVOKE UPDATE, DELETE ON TABLE webhook_processed_events FROM salon_app;
    END IF;
END
$$;
