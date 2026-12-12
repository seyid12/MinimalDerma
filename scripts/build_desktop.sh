#!/usr/bin/env bash
# Builds standalone MinimalDerma desktop binaries for Windows (.exe) and Linux:
#   1. Offline (zero-server): MinimalDerma.exe & MinimalDerma-linux
#   2. Online (connects directly to your VPS/domain in app window mode):
#      MinimalDerma-Online.exe & MinimalDerma-Online-linux
# Output goes into bin/desktop/ (ignored by git and Docker).
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

OUT_DIR="$ROOT_DIR/bin/desktop"
mkdir -p "$OUT_DIR"

echo "[1/4] Building Offline Windows 64-bit app (MinimalDerma.exe)..."
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w -H=windowsgui" -o "$OUT_DIR/MinimalDerma.exe" ./cmd/desktop

echo "[2/4] Building Offline Linux 64-bit app (MinimalDerma-linux)..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" -o "$OUT_DIR/MinimalDerma-linux" ./cmd/desktop

ONLINE_URL="${ONLINE_URL:-}"
if [ -z "$ONLINE_URL" ] && [ -f "$ROOT_DIR/.env" ]; then
  ONLINE_URL="$(grep -E '^ONLINE_URL=' "$ROOT_DIR/.env" | head -n1 | cut -d= -f2- | tr -d '"' | tr -d "'" || true)"
fi

if [ -n "$ONLINE_URL" ]; then
  echo "[3/4] Building Online Windows 64-bit app (MinimalDerma-Online.exe -> $ONLINE_URL)..."
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w -H=windowsgui -X main.defaultURL=$ONLINE_URL" \
    -o "$OUT_DIR/MinimalDerma-Online.exe" ./cmd/online-launcher

  echo "[4/4] Building Online Linux 64-bit app (MinimalDerma-Online-linux -> $ONLINE_URL)..."
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w -X main.defaultURL=$ONLINE_URL" \
    -o "$OUT_DIR/MinimalDerma-Online-linux" ./cmd/online-launcher
else
  echo "[3/4] SKIP Online desktop apps: set ONLINE_URL=http://... (or add ONLINE_URL=... to .env) to build MinimalDerma-Online.exe"
fi

ls -lh "$OUT_DIR"
echo "Done!"
