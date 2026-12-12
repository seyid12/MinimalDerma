#!/usr/bin/env bash
# Restores a MinimalDerma PostgreSQL .dump backup created by scripts/backup_postgres.sh.
# Usage: ./scripts/restore_postgres.sh /opt/salon-saas/backups/salon_saas_YYYYMMDD_HHMMSS.dump [--yes]
set -euo pipefail

if [ $# -lt 1 ]; then
  echo "Usage: $0 <backup.dump> [--yes]" >&2
  exit 1
fi

DUMP_FILE="$1"
AUTO_YES="${2:-}"

if [ ! -f "$DUMP_FILE" ]; then
  echo "ERROR: Backup file not found: $DUMP_FILE" >&2
  exit 1
fi

APP_DIR="${APP_DIR:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}"
CONTAINER_NAME="${CONTAINER_NAME:-salon_prod_postgres}"
API_CONTAINER="${API_CONTAINER:-salon_prod_api}"

read_env_var() {
  local key="$1"
  local default_val="$2"
  local val=""
  if [ -f "$APP_DIR/.env" ]; then
    val="$(grep -E "^${key}=" "$APP_DIR/.env" | head -n1 | cut -d= -f2- | tr -d '"' | tr -d "'" || true)"
  fi
  if [ -n "$val" ]; then
    printf '%s' "$val"
  else
    printf '%s' "$default_val"
  fi
}

DB_NAME="${POSTGRES_DB:-$(read_env_var POSTGRES_DB salon_saas)}"
DB_USER="${POSTGRES_ADMIN_USER:-$(read_env_var POSTGRES_ADMIN_USER salon_admin)}"

# Verify dump integrity before touching production database
if ! docker exec -i "$CONTAINER_NAME" pg_restore --list < "$DUMP_FILE" >/dev/null; then
  echo "ERROR: Dump file failed pg_restore --list verification!" >&2
  exit 1
fi

if [ "$AUTO_YES" != "--yes" ]; then
  echo "WARNING: This will overwrite database '$DB_NAME' with: $DUMP_FILE"
  read -r -p "Type 'RESTORE' to confirm: " CONFIRM
  if [ "$CONFIRM" != "RESTORE" ]; then
    echo "Cancelled."
    exit 1
  fi
fi

echo "[1/4] Creating safety pre-restore backup..."
"$APP_DIR/scripts/backup_postgres.sh"

echo "[2/4] Stopping $API_CONTAINER..."
docker stop "$API_CONTAINER" >/dev/null 2>&1 || true

echo "[3/4] Restoring database '$DB_NAME' from $DUMP_FILE..."
docker exec -i "$CONTAINER_NAME" \
  pg_restore -U "$DB_USER" -d "$DB_NAME" --clean --if-exists --no-owner --no-acl --single-transaction < "$DUMP_FILE"

echo "[4/4] Starting $API_CONTAINER..."
docker start "$API_CONTAINER" >/dev/null

echo "Restore completed successfully."
