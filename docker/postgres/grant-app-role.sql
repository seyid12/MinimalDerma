-- Grants least-privilege CRUD access to the non-superuser application role
-- while keeping DDL ownership under the migration/admin user and protecting
-- append-only financial/audit tables and migration metadata.
GRANT USAGE ON SCHEMA public TO salon_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO salon_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO salon_app;
GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO salon_app;

REVOKE INSERT, UPDATE, DELETE ON TABLE tenants FROM salon_app;
GRANT SELECT ON TABLE tenants TO salon_app;
REVOKE UPDATE, DELETE ON TABLE payment_transactions FROM salon_app;
REVOKE UPDATE, DELETE ON TABLE payment_splits FROM salon_app;
REVOKE UPDATE, DELETE ON TABLE package_events FROM salon_app;
REVOKE UPDATE, DELETE ON TABLE customer_consents FROM salon_app;
REVOKE UPDATE, DELETE ON TABLE webhook_processed_events FROM salon_app;

ALTER DEFAULT PRIVILEGES IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO salon_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public
    GRANT USAGE, SELECT ON SEQUENCES TO salon_app;
