-- 000008_security_and_kvkk.down.sql

DROP POLICY IF EXISTS tenant_isolation_customer_consents ON customer_consents;
DROP TABLE IF EXISTS customer_consents;

ALTER TABLE users DROP COLUMN IF EXISTS token_version;
