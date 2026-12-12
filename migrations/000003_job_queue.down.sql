-- 000003_job_queue.down.sql

DROP POLICY IF EXISTS tenant_isolation_job_queue ON job_queue;
ALTER TABLE job_queue DISABLE ROW LEVEL SECURITY;
DROP TABLE IF EXISTS job_queue;
