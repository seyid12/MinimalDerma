-- Clinical medical alert fields on customers + inventory stock tracking on products.
ALTER TABLE customers
    ADD COLUMN IF NOT EXISTS medical_flags JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS medical_alert TEXT NOT NULL DEFAULT '';

ALTER TABLE products
    ADD COLUMN IF NOT EXISTS stock_qty INTEGER NOT NULL DEFAULT 0 CHECK (stock_qty >= 0),
    ADD COLUMN IF NOT EXISTS low_stock_threshold INTEGER NOT NULL DEFAULT 3 CHECK (low_stock_threshold >= 0),
    ADD COLUMN IF NOT EXISTS track_stock BOOLEAN NOT NULL DEFAULT FALSE;
