-- 000023_receivable_product_items.up.sql
-- Stores optional retail products bundled inside a package sale receivable.
ALTER TABLE receivables
    ADD COLUMN IF NOT EXISTS product_items JSONB NOT NULL DEFAULT '[]'::jsonb;
