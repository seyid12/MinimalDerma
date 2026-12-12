#!/usr/bin/env bash
# Generates strong, cryptographically random production secrets suitable for .env.
# Usage: ./scripts/generate_prod_secrets.sh
set -euo pipefail

if ! command -v openssl >/dev/null 2>&1; then
  echo "ERROR: openssl is required to generate random secrets." >&2
  exit 1
fi

cat <<EOF
# === Generated Production Secrets ($(date -u +%FT%TZ)) ===
# Copy into .env (chmod 600 .env) and NEVER commit .env to git.
APP_ENV=production
ENABLE_DOCS=false
ALLOW_PUBLIC_REGISTRATION=false
REGISTRATION_INVITE_CODE=$(openssl rand -base64 24 | tr -d '\n/+=' | head -c 24)
SUPER_ADMIN_KEY=$(openssl rand -base64 32 | tr -d '\n/+=' | head -c 32)

JWT_SECRET=$(openssl rand -base64 48 | tr -d '\n')
JWT_TTL=8h
TOKEN_ENCRYPTION_KEY_HEX=$(openssl rand -hex 32)
METRICS_TOKEN=$(openssl rand -hex 32)

POSTGRES_ADMIN_PASSWORD=$(openssl rand -base64 32 | tr -d '\n/+=' | head -c 32)
APP_DB_PASSWORD=$(openssl rand -base64 32 | tr -d '\n/+=' | head -c 32)
BACKUP_GPG_PASSPHRASE=$(openssl rand -base64 36 | tr -d '\n')
EOF
