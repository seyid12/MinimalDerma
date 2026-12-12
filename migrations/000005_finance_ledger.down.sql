-- 000005_finance_ledger.down.sql

DROP POLICY IF EXISTS tenant_isolation_payment_splits ON payment_splits;
DROP POLICY IF EXISTS tenant_isolation_payment_transactions ON payment_transactions;
DROP POLICY IF EXISTS tenant_isolation_installments ON installments;
DROP POLICY IF EXISTS tenant_isolation_receivables ON receivables;

DROP TABLE IF EXISTS payment_splits;
DROP TABLE IF EXISTS payment_transactions;
DROP TABLE IF EXISTS installments;
DROP TABLE IF EXISTS receivables;

ALTER TABLE packages
    DROP COLUMN IF EXISTS status,
    DROP COLUMN IF EXISTS unit_list_price_snapshot,
    DROP COLUMN IF EXISTS package_price;
