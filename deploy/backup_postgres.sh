#!/usr/bin/env bash
# Daily PostgreSQL backup script with 14-day retention, optional GPG AES-256
# encryption, and optional off-site upload via rclone (Cloudflare R2 / S3).
#
# Recommended cron (every day at 03:15):
#   15 3 * * * /opt/salon-saas/deploy/backup_postgres.sh >> /var/log/salon-backup.log 2>&1

set -euo pipefail

BACKUP_DIR="${BACKUP_DIR:-/var/backups/salon-saas}"
RETENTION_DAYS="${RETENTION_DAYS:-14}"
PG_DB="${POSTGRES_DB:-salon_saas}"
PG_USER="${POSTGRES_ADMIN_USER:-salon_admin}"
DOCKER_CONTAINER="${PG_DOCKER_CONTAINER:-}" # Set to 'salon_prod_postgres' when using Docker Compose
GPG_PASSPHRASE="${BACKUP_GPG_PASSPHRASE:-}"
RCLONE_REMOTE="${BACKUP_RCLONE_REMOTE:-}"   # e.g., r2:salon-backups

mkdir -p "$BACKUP_DIR"
STAMP="$(date -u +%Y%m%d_%H%M%SZ)"
OUT_FILE="${BACKUP_DIR}/${PG_DB}_${STAMP}.dump"

echo "[$(date -u +%FT%TZ)] Starting PostgreSQL backup for ${PG_DB}..."

if [[ -n "$DOCKER_CONTAINER" ]]; then
  docker exec "$DOCKER_CONTAINER" pg_dump -U "$PG_USER" -d "$PG_DB" --format=custom --compress=9 > "$OUT_FILE"
else
  sudo -u postgres pg_dump -d "$PG_DB" --format=custom --compress=9 > "$OUT_FILE"
fi

FINAL_FILE="$OUT_FILE"
if [[ -n "$GPG_PASSPHRASE" ]]; then
  gpg --batch --yes --symmetric --cipher-algo AES256 --pinentry-mode loopback --passphrase-fd 3 -o "${OUT_FILE}.gpg" "$OUT_FILE" 3<<<"$GPG_PASSPHRASE"
  rm -f "$OUT_FILE"
  FINAL_FILE="${OUT_FILE}.gpg"
fi

chmod 600 "$FINAL_FILE"
echo "[$(date -u +%FT%TZ)] Created backup: ${FINAL_FILE} ($(du -h "$FINAL_FILE" | cut -f1))"

if [[ -n "$RCLONE_REMOTE" ]]; then
  rclone copy "$FINAL_FILE" "$RCLONE_REMOTE/"
  echo "[$(date -u +%FT%TZ)] Uploaded backup to ${RCLONE_REMOTE}/"
fi

find "$BACKUP_DIR" -type f \( -name "*.dump" -o -name "*.dump.gpg" \) -mtime +"$RETENTION_DAYS" -delete
echo "[$(date -u +%FT%TZ)] Backup finished cleanly."
