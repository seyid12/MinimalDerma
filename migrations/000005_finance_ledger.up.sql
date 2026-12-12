-- 000005_finance_ledger.up.sql
-- Cash Register, Multi-Method Split Payments, Installment Plans (Cari Hesap),
-- and Package Cancellation / Refund Settlement Engine with PostgreSQL RLS.

-- 1. Extend packages with commercial pricing snapshot & settlement lifecycle
ALTER TABLE packages
    ADD COLUMN IF NOT EXISTS package_price NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (package_price >= 0),
    ADD COLUMN IF NOT EXISTS unit_list_price_snapshot NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (unit_list_price_snapshot >= 0),
    ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'completed', 'cancelled_settled'));

-- Backfill unit_list_price_snapshot for any pre-existing packages
UPDATE packages p
SET unit_list_price_snapshot = s.price,
    package_price = CASE WHEN p.package_price = 0 THEN s.price * p.total_sessions ELSE p.package_price END
FROM services s
WHERE s.id = p.service_id AND p.unit_list_price_snapshot = 0;

-- 2. Receivables (Customer Cari Debt / Sales Contracts)
CREATE TABLE IF NOT EXISTS receivables (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    customer_id     UUID NOT NULL REFERENCES customers(id) ON DELETE RESTRICT,
    package_id      UUID NULL REFERENCES packages(id) ON DELETE SET NULL,
    appointment_id  UUID NULL REFERENCES appointments(id) ON DELETE SET NULL,
    description     TEXT NOT NULL,
    total_amount    NUMERIC(12, 2) NOT NULL CHECK (total_amount >= 0),
    paid_amount     NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (paid_amount >= 0),
    refunded_amount NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (refunded_amount >= 0),
    status          TEXT NOT NULL DEFAULT 'open'
                    CHECK (status IN ('open', 'partial', 'paid', 'settled', 'cancelled')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_receivables_tenant_customer ON receivables (tenant_id, customer_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_receivables_tenant_package ON receivables (tenant_id, package_id) WHERE package_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_receivables_tenant_status ON receivables (tenant_id, status);

-- 3. Installments (Peşinat & Taksit Vade Planı)
CREATE TABLE IF NOT EXISTS installments (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    receivable_id  UUID NOT NULL REFERENCES receivables(id) ON DELETE CASCADE,
    installment_no INTEGER NOT NULL CHECK (installment_no >= 1),
    due_date       DATE NOT NULL,
    amount         NUMERIC(12, 2) NOT NULL CHECK (amount > 0),
    paid_amount    NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (paid_amount >= 0 AND paid_amount <= amount),
    status         TEXT NOT NULL DEFAULT 'pending'
                   CHECK (status IN ('pending', 'partial', 'paid', 'cancelled')),
    paid_at        TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_installments_receivable_no UNIQUE (receivable_id, installment_no)
);

CREATE INDEX IF NOT EXISTS idx_installments_tenant_due ON installments (tenant_id, due_date)
    WHERE status IN ('pending', 'partial');
CREATE INDEX IF NOT EXISTS idx_installments_receivable ON installments (receivable_id, installment_no);

-- 4. Payment Transactions (Append-only Cash Register / Collection & Refund Ledger)
CREATE TABLE IF NOT EXISTS payment_transactions (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    receivable_id UUID NOT NULL REFERENCES receivables(id) ON DELETE RESTRICT,
    customer_id   UUID NOT NULL REFERENCES customers(id) ON DELETE RESTRICT,
    tx_type       TEXT NOT NULL CHECK (tx_type IN ('collection', 'refund')),
    total_amount  NUMERIC(12, 2) NOT NULL CHECK (total_amount > 0),
    note          TEXT NOT NULL DEFAULT '',
    created_by    UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_payment_transactions_tenant_date ON payment_transactions (tenant_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_payment_transactions_customer ON payment_transactions (tenant_id, customer_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_payment_transactions_receivable ON payment_transactions (receivable_id, created_at DESC);

-- 5. Payment Splits (Multi-Method Split Payments: Cash, Card, Bank Transfer, Gift Card/Points)
CREATE TABLE IF NOT EXISTS payment_splits (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    transaction_id UUID NOT NULL REFERENCES payment_transactions(id) ON DELETE CASCADE,
    method         TEXT NOT NULL CHECK (method IN ('cash', 'credit_card', 'bank_transfer', 'gift_card')),
    amount         NUMERIC(12, 2) NOT NULL CHECK (amount > 0),
    reference      TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_payment_splits_tenant_method ON payment_splits (tenant_id, method);
CREATE INDEX IF NOT EXISTS idx_payment_splits_tx ON payment_splits (transaction_id);

-- 6. Strict PostgreSQL Row-Level Security (RLS) on all financial tables
ALTER TABLE receivables ENABLE ROW LEVEL SECURITY;
ALTER TABLE receivables FORCE ROW LEVEL SECURITY;

ALTER TABLE installments ENABLE ROW LEVEL SECURITY;
ALTER TABLE installments FORCE ROW LEVEL SECURITY;

ALTER TABLE payment_transactions ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_transactions FORCE ROW LEVEL SECURITY;

ALTER TABLE payment_splits ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_splits FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_isolation_receivables ON receivables;
CREATE POLICY tenant_isolation_receivables ON receivables
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

DROP POLICY IF EXISTS tenant_isolation_installments ON installments;
CREATE POLICY tenant_isolation_installments ON installments
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

DROP POLICY IF EXISTS tenant_isolation_payment_transactions ON payment_transactions;
CREATE POLICY tenant_isolation_payment_transactions ON payment_transactions
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());

DROP POLICY IF EXISTS tenant_isolation_payment_splits ON payment_splits;
CREATE POLICY tenant_isolation_payment_splits ON payment_splits
    USING (tenant_id = app_current_tenant_id() OR app_rls_bypassed())
    WITH CHECK (tenant_id = app_current_tenant_id() OR app_rls_bypassed());
