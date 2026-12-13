-- 000026_next_session_staff.up.sql
-- Stores a per-package one-time specialist request for the customer's upcoming session
-- (automatically fulfilled/cleared or replaced when that session is logged).

ALTER TABLE packages
    ADD COLUMN IF NOT EXISTS next_session_staff_name TEXT NOT NULL DEFAULT '';
