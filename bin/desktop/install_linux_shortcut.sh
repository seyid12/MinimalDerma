#!/usr/bin/env bash
# Installs a MinimalDerma desktop & application menu shortcut with the official logo icon on Linux.
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN_PATH="$DIR/MinimalDerma-Online-linux"
ICON_PATH="$DIR/MinimalDerma.png"

if [ ! -f "$BIN_PATH" ]; then
  echo "ERROR: $BIN_PATH bulunamadı." >&2
  exit 1
fi
chmod +x "$BIN_PATH"

APP_DIR="$HOME/.local/share/applications"
mkdir -p "$APP_DIR"

DESKTOP_CONTENT="[Desktop Entry]
Version=1.0
Type=Application
Name=MinimalDerma
Comment=Güzellik Salonu Müşteri, Seans ve Taksit Takip Paneli
Exec=\"$BIN_PATH\"
Icon=$ICON_PATH
Terminal=false
Categories=Office;Utility;
StartupWMClass=MinimalDerma
"

printf '%s' "$DESKTOP_CONTENT" > "$APP_DIR/MinimalDerma.desktop"
chmod +x "$APP_DIR/MinimalDerma.desktop"

for DESK in "$HOME/Masaüstü" "$HOME/Desktop"; do
  if [ -d "$DESK" ]; then
    printf '%s' "$DESKTOP_CONTENT" > "$DESK/MinimalDerma.desktop"
    chmod +x "$DESK/MinimalDerma.desktop"
    echo "Masaüstü kısayolu oluşturuldu: $DESK/MinimalDerma.desktop"
    break
  fi
done

echo "Uygulama menüsü kısayolu oluşturuldu: $APP_DIR/MinimalDerma.desktop"
