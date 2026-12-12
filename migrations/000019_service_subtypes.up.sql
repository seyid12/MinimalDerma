-- 000019_service_subtypes.up.sql
-- Adds optional sub-types / sub-headings to services (e.g. Cilt Bakımı -> Klasik,
-- Medikal, Hydrafacial, Dermapen) and records the chosen sub_type on packages.

ALTER TABLE services
    ADD COLUMN IF NOT EXISTS sub_types JSONB NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE packages
    ADD COLUMN IF NOT EXISTS sub_type TEXT NOT NULL DEFAULT '';
