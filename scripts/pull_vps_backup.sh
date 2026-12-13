#!/usr/bin/env bash
# Pulls the latest verified PostgreSQL backup + SHA-256 checksum from the production VPS
# to local off-site storage (./backups/offsite, gitignored) and verifies SHA-256 integrity.
# Usage: VPS_HOST=root@212.68.34.252 ./scripts/pull_vps_backup.sh
set -euo pipefail

VPS_HOST="${VPS_HOST:-root@212.68.34.252}"
REMOTE_DIR="${REMOTE_DIR:-/opt/salon-saas/backups}"
APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LOCAL_DIR="${LOCAL_DIR:-$APP_DIR/backups/offsite}"
RETENTION_DAYS="${RETENTION_DAYS:-30}"

umask 077
mkdir -p "$LOCAL_DIR"
chmod 700 "$LOCAL_DIR"

LATEST_DUMP="$(ssh -o StrictHostKeyChecking=no "$VPS_HOST" "ls -1t ${REMOTE_DIR}/salon_saas_*.dump 2>/dev/null | head -n 1")"
if [ -z "$LATEST_DUMP" ]; then
  echo "ERROR: No backup dump found on ${VPS_HOST}:${REMOTE_DIR}" >&2
  exit 1
fi

BASENAME="$(basename "$LATEST_DUMP")"
echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] Downloading off-site copy: ${BASENAME} ..."
scp -o StrictHostKeyChecking=no "${VPS_HOST}:${LATEST_DUMP}" "${LOCAL_DIR}/${BASENAME}"
scp -o StrictHostKeyChecking=no "${VPS_HOST}:${LATEST_DUMP}.sha256" "${LOCAL_DIR}/${BASENAME}.sha256" 2>/dev/null || true

if [ -f "${LOCAL_DIR}/${BASENAME}.sha256" ]; then
  EXPECTED_HASH="$(awk '{print $1}' "${LOCAL_DIR}/${BASENAME}.sha256")"
  ACTUAL_HASH="$(sha256sum "${LOCAL_DIR}/${BASENAME}" | awk '{print $1}')"
  if [ "$EXPECTED_HASH" != "$ACTUAL_HASH" ]; then
    echo "ERROR: SHA-256 checksum mismatch for ${LOCAL_DIR}/${BASENAME}!" >&2
    exit 1
  fi
  echo "OK: SHA-256 verified (${ACTUAL_HASH})"
fi

chmod 600 "${LOCAL_DIR}/${BASENAME}"
find "$LOCAL_DIR" -maxdepth 1 -type f -name "salon_saas_*.dump*" -mtime +"$RETENTION_DAYS" -delete
echo "Off-site backup stored at: ${LOCAL_DIR}/${BASENAME} ($(du -h "${LOCAL_DIR}/${BASENAME}" | awk '{print $1}'))"
