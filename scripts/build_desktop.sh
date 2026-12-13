#!/usr/bin/env bash
# Builds standalone MinimalDerma Online desktop launcher binaries for Windows (.exe) and Linux.
# Embeds the MinimalDerma icon into MinimalDerma-Online.exe via Windows .syso resource.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

OUT_DIR="$ROOT_DIR/bin/desktop"
mkdir -p "$OUT_DIR"

ONLINE_URL="${ONLINE_URL:-}"
if [ -z "$ONLINE_URL" ] && [ -f "$ROOT_DIR/.env" ]; then
  ONLINE_URL="$(grep -E '^ONLINE_URL=' "$ROOT_DIR/.env" | head -n1 | cut -d= -f2- | tr -d '"' | tr -d "'" || true)"
fi

if [ -z "$ONLINE_URL" ]; then
  echo "ERROR: ONLINE_URL is required (set ONLINE_URL=http://... or add ONLINE_URL=... to .env)." >&2
  exit 1
fi

if [ -f "$ROOT_DIR/web/static/logo.png" ] && command -v python3 >/dev/null 2>&1; then
  echo "[0/2] Embedding MinimalDerma icon into Windows resource (.syso)..."
  python3 "$ROOT_DIR/scripts/generate_win_icon.py" \
    "$ROOT_DIR/web/static/logo.png" \
    "$ROOT_DIR/cmd/online-launcher/rsrc_windows_amd64.syso"
  cp "$ROOT_DIR/web/static/logo.png" "$OUT_DIR/MinimalDerma.png"
fi

echo "[1/2] Building Online Windows 64-bit launcher (MinimalDerma-Online.exe -> $ONLINE_URL)..."
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w -H=windowsgui -X main.defaultURL=$ONLINE_URL" \
  -o "$OUT_DIR/MinimalDerma-Online.exe" ./cmd/online-launcher

echo "[2/2] Building Online Linux 64-bit launcher (MinimalDerma-Online-linux -> $ONLINE_URL)..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w -X main.defaultURL=$ONLINE_URL" \
  -o "$OUT_DIR/MinimalDerma-Online-linux" ./cmd/online-launcher

ls -lh "$OUT_DIR"
echo "Done!"
