#!/usr/bin/env bash
# Full end-to-end verification of the Go catalog app:
#   build binary → fresh temp DB → seed demo data → start server on :8091 → run Playwright checks → stop server.
#
# Requirements: Go >= 1.26, Node >= 20, a Chrome/Chromium binary (CHROME_PATH, default /usr/bin/google-chrome),
#               and `npm install` in this folder (installs playwright-core).
set -euo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$HERE/.." && pwd)"
PORT="${PORT:-8091}"
DATA="$(mktemp -d "${TMPDIR:-/tmp}/katalog-e2e-XXXXXX")"
BIN="$DATA/catalog"

cleanup() {
  if [ -n "${SPID:-}" ] && kill -0 "$SPID" 2>/dev/null; then kill "$SPID" 2>/dev/null || true; wait "$SPID" 2>/dev/null || true; fi
  if [ "${KEEP_DATA:-0}" != "1" ]; then rm -rf "$DATA"; fi
}
trap cleanup EXIT

echo "==> building binary (CGO_ENABLED=0)"
( cd "$ROOT" && CGO_ENABLED=0 go build -tags nodynamic -o "$BIN" ./cmd/catalog )

export APP_DB_PATH="$DATA/catalog.db" APP_MEDIA_DIR="$DATA/media"
export APP_BASE_URL="http://127.0.0.1:$PORT" APP_ADDR="127.0.0.1:$PORT" APP_PAGE_SIZE=9
export ADMIN_EMAIL="admin@test.local" ADMIN_PASS="admin12345"

echo "==> seeding demo data (20 products + generated placeholder WebP images)"
"$BIN" seed-demo -email "$ADMIN_EMAIL" -password "$ADMIN_PASS" > "$DATA/seed.log" 2>&1 || { cat "$DATA/seed.log"; exit 1; }

echo "==> starting server on 127.0.0.1:$PORT"
"$BIN" serve > "$DATA/server.log" 2>&1 &
SPID=$!
for _ in $(seq 1 50); do
  if curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.2
done

echo "==> running e2e checks"
( cd "$HERE" && BASE="http://127.0.0.1:$PORT" node prod-test.mjs )
RC=$?

echo "==> server errors/warnings (if any):"
grep -E 'level=(ERROR|WARN)' "$DATA/server.log" | tail -10 || true
exit $RC
