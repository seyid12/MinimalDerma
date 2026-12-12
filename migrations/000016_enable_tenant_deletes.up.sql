-- 000016_enable_tenant_deletes.up.sql
-- Grants tenant-scoped DELETE (strictly enforced by PostgreSQL FORCE RLS) on
-- child ledger/event/consent tables so salon owners can cleanly delete mistaken
-- customers, packages, installments, session logs, and services.
-- UPDATE remains revoked on these audit/ledger tables.

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        GRANT DELETE ON TABLE payment_transactions TO salon_app;
        GRANT DELETE ON TABLE payment_splits TO salon_app;
        GRANT DELETE ON TABLE package_events TO salon_app;
        GRANT DELETE ON TABLE customer_consents TO salon_app;
    END IF;
END
$$;
