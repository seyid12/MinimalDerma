-- 000001_init_schema.up.sql
-- Multi-Tenant Epilation & Beauty Salon SaaS Core Schema

CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS btree_gist;

-- ============================================================================
-- 1. TENANTS
-- ============================================================================
CREATE TABLE tenants (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL UNIQUE,
    timezone    TEXT NOT NULL DEFAULT 'Europe/Istanbul',
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_tenants_is_active ON tenants (is_active) WHERE is_active = TRUE;

-- ============================================================================
-- 2. TENANT WHATSAPP CONFIGS
-- ============================================================================
CREATE TABLE tenant_whatsapp_configs (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id               UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    waba_id                 TEXT NOT NULL,
    phone_number_id         TEXT NOT NULL UNIQUE,
    access_token_encrypted  BYTEA NOT NULL,
    is_verified             BOOLEAN NOT NULL DEFAULT FALSE,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_tenant_whatsapp_tenant UNIQUE (tenant_id)
);

CREATE INDEX idx_tenant_whatsapp_configs_tenant_id ON tenant_whatsapp_configs (tenant_id);

-- ============================================================================
-- 3. USERS
-- ============================================================================
CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    full_name     TEXT NOT NULL,
    email         TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL CHECK (role IN ('salon_owner', 'reception', 'specialist')),
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_users_tenant_email UNIQUE (tenant_id, email)
);

CREATE INDEX idx_users_tenant_id ON users (tenant_id);
CREATE INDEX idx_users_email_lower ON users (LOWER(email));

-- ============================================================================
-- 4. CUSTOMERS
-- ============================================================================
CREATE TABLE customers (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    full_name       TEXT NOT NULL,
    phone           TEXT NOT NULL CHECK (phone ~ '^\+[1-9][0-9]{6,14}$'),
    wa_id           TEXT,
    email           TEXT,
    skin_type_notes TEXT NOT NULL DEFAULT '',
    whatsapp_opt_in BOOLEAN NOT NULL DEFAULT TRUE,
    email_opt_in    BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_customers_tenant_phone UNIQUE (tenant_id, phone)
);

CREATE INDEX idx_customers_tenant_id ON customers (tenant_id);
CREATE INDEX idx_customers_tenant_wa_id ON customers (tenant_id, wa_id) WHERE wa_id IS NOT NULL;
CREATE INDEX idx_customers_tenant_email ON customers (tenant_id, LOWER(email)) WHERE email IS NOT NULL;

-- ============================================================================
-- 5. SERVICES
-- ============================================================================
CREATE TABLE services (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    duration_min INTEGER NOT NULL CHECK (duration_min > 0),
    buffer_min   INTEGER NOT NULL DEFAULT 0 CHECK (buffer_min >= 0),
    price        NUMERIC(12, 2) NOT NULL CHECK (price >= 0),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_services_tenant_name UNIQUE (tenant_id, name)
);

CREATE INDEX idx_services_tenant_id ON services (tenant_id);

-- ============================================================================
-- 6. STAFF OR ROOMS (Bookable Resources)
-- ============================================================================
CREATE TABLE staff_or_rooms (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    role       TEXT NOT NULL CHECK (role IN ('specialist', 'device', 'room')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_staff_or_rooms_tenant_name UNIQUE (tenant_id, name)
);

CREATE INDEX idx_staff_or_rooms_tenant_id ON staff_or_rooms (tenant_id);

-- ============================================================================
-- 7. PACKAGES (Multi-Session Epilation / Beauty Packages)
-- ============================================================================
CREATE TABLE packages (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    customer_id        UUID NOT NULL REFERENCES customers(id) ON DELETE RESTRICT,
    service_id         UUID NOT NULL REFERENCES services(id) ON DELETE RESTRICT,
    total_sessions     INTEGER NOT NULL CHECK (total_sessions > 0),
    remaining_sessions INTEGER NOT NULL CHECK (remaining_sessions >= 0 AND remaining_sessions <= total_sessions),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_packages_tenant_customer ON packages (tenant_id, customer_id);
CREATE INDEX idx_packages_tenant_service ON packages (tenant_id, service_id);

-- ============================================================================
-- 8. APPOINTMENTS (with GiST Double-Booking Exclusion Constraint)
-- ============================================================================
CREATE TABLE appointments (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    customer_id       UUID NOT NULL REFERENCES customers(id) ON DELETE RESTRICT,
    service_id        UUID NOT NULL REFERENCES services(id) ON DELETE RESTRICT,
    resource_id       UUID NOT NULL REFERENCES staff_or_rooms(id) ON DELETE RESTRICT,
    package_id        UUID NULL REFERENCES packages(id) ON DELETE SET NULL,
    start_at          TIMESTAMPTZ NOT NULL,
    end_at            TIMESTAMPTZ NOT NULL,
    blocked_until     TIMESTAMPTZ NOT NULL,
    status            TEXT NOT NULL DEFAULT 'pending'
                      CHECK (status IN ('pending', 'confirmed', 'completed', 'cancelled', 'no_show')),
    reminder_24h_sent BOOLEAN NOT NULL DEFAULT FALSE,
    reminder_2h_sent  BOOLEAN NOT NULL DEFAULT FALSE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_appointments_time_order CHECK (end_at > start_at AND blocked_until >= end_at),
    -- Database-level double-booking prevention covering [start_at, end_at + buffer_min)
    CONSTRAINT excl_appointments_resource_overlap EXCLUDE USING gist (
        tenant_id WITH =,
        resource_id WITH =,
        tstzrange(start_at, blocked_until, '[)') WITH &&
    ) WHERE (status IN ('pending', 'confirmed'))
);

CREATE INDEX idx_appointments_tenant_start ON appointments (tenant_id, start_at);
CREATE INDEX idx_appointments_tenant_resource_start ON appointments (tenant_id, resource_id, start_at);
CREATE INDEX idx_appointments_tenant_customer ON appointments (tenant_id, customer_id, start_at DESC);
CREATE INDEX idx_appointments_reminder_24h ON appointments (start_at)
    WHERE status IN ('pending', 'confirmed') AND reminder_24h_sent = FALSE;
CREATE INDEX idx_appointments_reminder_2h ON appointments (start_at)
    WHERE status IN ('pending', 'confirmed') AND reminder_2h_sent = FALSE;

-- ============================================================================
-- 9. NOTIFICATION LOGS
-- ============================================================================
CREATE TABLE notification_logs (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    appointment_id      UUID NOT NULL REFERENCES appointments(id) ON DELETE CASCADE,
    channel             TEXT NOT NULL CHECK (channel IN ('whatsapp', 'email')),
    provider_message_id TEXT,
    idempotency_key     TEXT NOT NULL UNIQUE,
    status              TEXT NOT NULL DEFAULT 'queued'
                        CHECK (status IN ('queued', 'sent', 'delivered', 'read', 'failed', 'skipped')),
    error_detail        TEXT,
    sent_at             TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_notification_logs_tenant_appointment ON notification_logs (tenant_id, appointment_id);
CREATE INDEX idx_notification_logs_provider_msg ON notification_logs (provider_message_id)
    WHERE provider_message_id IS NOT NULL;
