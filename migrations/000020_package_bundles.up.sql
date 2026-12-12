-- Multi-service bundle support: group multiple per-service packages under a single installment plan.
ALTER TABLE packages ADD COLUMN IF NOT EXISTS bundle_id UUID;
ALTER TABLE receivables ADD COLUMN IF NOT EXISTS bundle_id UUID;

CREATE INDEX IF NOT EXISTS idx_packages_tenant_bundle
    ON packages (tenant_id, bundle_id)
    WHERE bundle_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_receivables_tenant_bundle
    ON receivables (tenant_id, bundle_id)
    WHERE bundle_id IS NOT NULL;
