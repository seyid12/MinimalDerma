-- 000016_enable_tenant_deletes.down.sql
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
        REVOKE DELETE ON TABLE payment_transactions FROM salon_app;
        REVOKE DELETE ON TABLE payment_splits FROM salon_app;
        REVOKE DELETE ON TABLE package_events FROM salon_app;
        REVOKE DELETE ON TABLE customer_consents FROM salon_app;
    END IF;
END
$$;
