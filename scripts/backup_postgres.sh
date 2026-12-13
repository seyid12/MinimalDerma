#!/usr/bin/env bash
# Automated PostgreSQL backup script for MinimalDerma production (Docker Compose).
# Creates a verified compressed custom-format dump (.dump), enforces 0600 permissions,
# and prunes backups older than RETENTION_DAYS (default: 14).
set -euo pipefail

APP_DIR="${APP_DIR:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}"
BACKUP_DIR="${BACKUP_DIR:-$APP_DIR/backups}"
CONTAINER_NAME="${CONTAINER_NAME:-salon_prod_postgres}"
RETENTION_DAYS="${RETENTION_DAYS:-14}"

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

umask 077
mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

STAMP="$(date -u +%Y%m%d_%H%M%S)"
FINAL_FILE="$BACKUP_DIR/${DB_NAME}_${STAMP}.dump"
TMP_FILE="${FINAL_FILE}.tmp"

cleanup() {
  rm -f "$TMP_FILE"
}
trap cleanup EXIT

echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Starting backup of database '$DB_NAME' from container '$CONTAINER_NAME'..."

docker exec "$CONTAINER_NAME" \
  pg_dump -U "$DB_USER" -d "$DB_NAME" -Fc --no-owner --no-acl > "$TMP_FILE"

if [ ! -s "$TMP_FILE" ]; then
  echo "ERROR: Backup file is empty!" >&2
  exit 1
fi

# Verify archive integrity via pg_restore --list inside the container
if ! docker exec -i "$CONTAINER_NAME" pg_restore --list < "$TMP_FILE" >/dev/null; then
  echo "ERROR: Backup integrity verification (pg_restore --list) failed!" >&2
  exit 1
fi

chmod 600 "$TMP_FILE"
mv "$TMP_FILE" "$FINAL_FILE"

# Generate SHA-256 checksum sidecar for tamper/corruption verification
sha256sum "$FINAL_FILE" > "${FINAL_FILE}.sha256"
chmod 600 "${FINAL_FILE}.sha256"

SIZE_HUMAN="$(du -h "$FINAL_FILE" | awk '{print $1}')"
echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Backup verified and saved: $FINAL_FILE ($SIZE_HUMAN)"

# Optional off-site replication (configure OFFSITE_RCLONE_DEST or OFFSITE_RSYNC_DEST in .env)
OFFSITE_RCLONE_DEST="${OFFSITE_RCLONE_DEST:-$(read_env_var OFFSITE_RCLONE_DEST '')}"
OFFSITE_RSYNC_DEST="${OFFSITE_RSYNC_DEST:-$(read_env_var OFFSITE_RSYNC_DEST '')}"
if [ -n "$OFFSITE_RCLONE_DEST" ] && command -v rclone >/dev/null 2>&1; then
  echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Replicating backup off-site via rclone -> $OFFSITE_RCLONE_DEST ..."
  rclone copy "$FINAL_FILE" "$OFFSITE_RCLONE_DEST"
  rclone copy "${FINAL_FILE}.sha256" "$OFFSITE_RCLONE_DEST"
  echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Off-site rclone replication completed."
elif [ -n "$OFFSITE_RSYNC_DEST" ] && command -v rsync >/dev/null 2>&1; then
  echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Replicating backup off-site via rsync -> $OFFSITE_RSYNC_DEST ..."
  rsync -az "$FINAL_FILE" "${FINAL_FILE}.sha256" "$OFFSITE_RSYNC_DEST"
  echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Off-site rsync replication completed."
fi

# Prune backups older than RETENTION_DAYS
DELETED_COUNT="$(find "$BACKUP_DIR" -maxdepth 1 -type f \( -name "${DB_NAME}_*.dump" -o -name "${DB_NAME}_*.dump.sha256" \) -mtime +"$RETENTION_DAYS" -print -delete | wc -l | tr -d ' ')"
TOTAL_COUNT="$(find "$BACKUP_DIR" -maxdepth 1 -type f -name "${DB_NAME}_*.dump" | wc -l | tr -d ' ')"
echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Retention (${RETENTION_DAYS}d): pruned=${DELETED_COUNT}, kept=${TOTAL_COUNT}"
