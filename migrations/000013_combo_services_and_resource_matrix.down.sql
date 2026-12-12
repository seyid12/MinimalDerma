-- 000013_combo_services_and_resource_matrix.down.sql
ALTER TABLE appointments
    DROP COLUMN IF EXISTS total_list_price,
    DROP COLUMN IF EXISTS extra_service_names,
    DROP COLUMN IF EXISTS extra_service_ids;

DROP TABLE IF EXISTS service_resources;
