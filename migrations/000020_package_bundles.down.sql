DROP INDEX IF EXISTS idx_receivables_tenant_bundle;
DROP INDEX IF EXISTS idx_packages_tenant_bundle;
ALTER TABLE receivables DROP COLUMN IF EXISTS bundle_id;
ALTER TABLE packages DROP COLUMN IF EXISTS bundle_id;
