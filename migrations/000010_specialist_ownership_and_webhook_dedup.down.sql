-- 000010_specialist_ownership_and_webhook_dedup.down.sql
DROP TABLE IF EXISTS webhook_processed_events;
DROP INDEX IF EXISTS idx_staff_or_rooms_tenant_user;
ALTER TABLE staff_or_rooms DROP COLUMN IF EXISTS user_id;
