ALTER TABLE products
    DROP COLUMN IF EXISTS track_stock,
    DROP COLUMN IF EXISTS low_stock_threshold,
    DROP COLUMN IF EXISTS stock_qty;

ALTER TABLE customers
    DROP COLUMN IF EXISTS medical_alert,
    DROP COLUMN IF EXISTS medical_flags;
