#!/usr/bin/env bash
# Automated security verification script for Salon SaaS.
# Checks static frontend CSP hygiene, git secret hygiene, Go vet, race tests,
# and Go vulnerability database (govulncheck) if installed.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "[1/5] Checking static frontend for inline JS event handlers..."
if grep -rnE "on(click|change|submit|input|error|load)=" web/static/ >/dev/null 2>&1; then
  echo "FAIL: Inline JS event handlers found in web/static/ (violates strict CSP):" >&2
  grep -rnE "on(click|change|submit|input|error|load)=" web/static/ >&2
  exit 1
fi
echo "OK: Zero inline JS event handlers."

echo "[2/5] Checking frontend for forbidden localStorage JWT writes..."
if grep -rnE "localStorage\.(setItem|getItem)\(['\"]salon_jwt" web/static/ >/dev/null 2>&1; then
  echo "FAIL: localStorage JWT usage detected in web/static/!" >&2
  exit 1
fi
echo "OK: No localStorage JWT usage."

echo "[3/5] Checking git secret hygiene (.env not tracked)..."
if command -v git >/dev/null 2>&1 && git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  if git ls-files --error-unmatch .env >/dev/null 2>&1; then
    echo "FAIL: .env is tracked by git! Remove it with: git rm --cached .env" >&2
    exit 1
  fi
fi
echo "OK: .env is not tracked."

echo "[4/5] Running go vet & race-enabled security/unit tests..."
go vet ./...
go test -race ./...
echo "OK: go vet and go test -race passed."

echo "[5/5] Checking Go dependencies with govulncheck..."
if command -v govulncheck >/dev/null 2>&1; then
  govulncheck ./...
else
  echo "SKIP: govulncheck not installed. Install with: go install golang.org/x/vuln/cmd/govulncheck@latest"
fi

echo "All security checks completed successfully."
