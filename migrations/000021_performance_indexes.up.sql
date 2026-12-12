-- Composite indexes for server-side dashboard summaries, paginated lists, and installment filtering at scale.
CREATE INDEX IF NOT EXISTS idx_installments_tenant_status_due
    ON installments (tenant_id, status, due_date, installment_no);

CREATE INDEX IF NOT EXISTS idx_packages_tenant_customer_status
    ON packages (tenant_id, customer_id, status, remaining_sessions);

CREATE INDEX IF NOT EXISTS idx_customers_tenant_created
    ON customers (tenant_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_package_events_tenant_pkg_type
    ON package_events (tenant_id, package_id, event_type, created_at DESC);
