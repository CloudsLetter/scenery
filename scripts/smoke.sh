#!/usr/bin/env bash
# End-to-end smoke against a real server binary, SQLite, local storage and
# libvips: setup → login → upload → dedup → batch → trash/restore → album →
# password share → delivery headers → private signing → cleanup.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
# shellcheck disable=SC1091
source scripts/bootstrap/env.sh

TMP="$(mktemp -d -t scenery-smoke.XXXXXX)"
PORT="${SCENERY_SMOKE_PORT:-18080}"
BASE="http://127.0.0.1:${PORT}"
JAR="$TMP/cookies.txt"
SHARE_JAR="$TMP/share-cookies.txt"
LOG="$TMP/server.log"
BIN="$TMP/scenery"

cleanup() {
  if [ -n "${SERVER_PID:-}" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT

fail() { echo "✗ smoke: $*" >&2; [ -f "$LOG" ] && tail -40 "$LOG" >&2 || true; exit 1; }
assert_eq() { [ "$1" = "$2" ] || fail "$3: got '$1', want '$2'"; }

echo "→ building server binary"
(cd apps/server && go build -o "$BIN" ./cmd/scenery)

echo "→ starting server on $BASE"
WEB_DIR=""
if [ -f "$ROOT/apps/web/dist/index.html" ]; then
  WEB_DIR="$ROOT/apps/web/dist"
fi
SCENERY_ADDR="127.0.0.1:${PORT}" \
SCENERY_DATA_DIR="$TMP/data" \
SCENERY_PUBLIC_URL="$BASE" \
SCENERY_WEB_DIR="$WEB_DIR" \
SCENERY_SECRET_KEY="$(printf '42%.0s' {1..32})" \
"$BIN" >"$LOG" 2>&1 &
SERVER_PID=$!

for _ in $(seq 1 80); do
  if curl -fsS "$BASE/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.25
done
curl -fsS "$BASE/healthz" >/dev/null || fail "server did not become healthy"

echo "→ static SPA fallback"
if [ -n "$WEB_DIR" ]; then
  for path in / /gallery; do
    CODE="$(curl -sS -o "$TMP/index.html" -w '%{http_code}' "$BASE$path")"
    assert_eq "$CODE" "200" "static $path status"
    grep -q '<div id="root"></div>' "$TMP/index.html" || fail "static $path did not serve SPA index"
  done
  curl -fsS -D "$TMP/index.h" -o /dev/null "$BASE/gallery"
  grep -qi '^Cache-Control: no-cache' "$TMP/index.h" || fail "SPA index missing no-cache"
  grep -qi '^Content-Security-Policy:' "$TMP/index.h" || fail "SPA index missing CSP"
  MISSING_ASSET_CODE="$(curl -sS -o /dev/null -w '%{http_code}' "$BASE/assets/missing.js")"
  assert_eq "$MISSING_ASSET_CODE" "404" "missing static asset status"
else
  echo "· apps/web/dist not built; skipping static SPA fallback smoke"
fi

json() { node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const j=JSON.parse(s);const p=process.argv[1].split(".");let v=j;for(const k of p)v=v?.[k];process.stdout.write(typeof v==="object"?JSON.stringify(v):String(v??""));})' "$1"; }

echo "→ bootstrap & setup"
BOOT="$(curl -fsS "$BASE/api/v1/system/bootstrap")"
assert_eq "$(printf '%s' "$BOOT" | json data.setup_completed)" "false" "fresh setup_completed"

SETUP_CODE="$(curl -sS -o "$TMP/setup.json" -w '%{http_code}' -X POST "$BASE/api/v1/system/setup" \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","email":"admin@example.com","password":"password-12345","site_name":"Smoke Scenery"}')"
assert_eq "$SETUP_CODE" "201" "setup status"

echo "→ login"
LOGIN_CODE="$(curl -sS -c "$JAR" -o "$TMP/login.json" -w '%{http_code}' -X POST "$BASE/api/v1/auth/login" \
  -H 'Content-Type: application/json' \
  -d '{"identifier":"admin@example.com","password":"password-12345"}')"
assert_eq "$LOGIN_CODE" "200" "login status"
CSRF="$(cat "$TMP/login.json" | json data.csrf_token)"
[ -n "$CSRF" ] || fail "missing CSRF token"

echo "→ upload + dedup"
UP1_CODE="$(curl -sS -b "$JAR" -o "$TMP/up1.json" -w '%{http_code}' -X POST "$BASE/api/v1/images" \
  -H "X-CSRF-Token: $CSRF" -F "file=@apps/server/test/fixtures/jpeg_plain.jpg;filename=smoke one.jpg")"
assert_eq "$UP1_CODE" "201" "first upload"
SHORT1="$(cat "$TMP/up1.json" | json data.short_id)"
SLUG1="$(cat "$TMP/up1.json" | json data.slug_filename)"
RAW1="$(cat "$TMP/up1.json" | json data.links.raw)"
assert_eq "$RAW1" "$BASE/i/$SHORT1/$SLUG1" "raw link"

UP2_CODE="$(curl -sS -b "$JAR" -o "$TMP/up2.json" -w '%{http_code}' -X POST "$BASE/api/v1/images" \
  -H "X-CSRF-Token: $CSRF" -F "file=@apps/server/test/fixtures/jpeg_plain.jpg;filename=smoke two.jpg")"
assert_eq "$UP2_CODE" "201" "dedup upload"
SHORT2="$(cat "$TMP/up2.json" | json data.short_id)"
[ "$SHORT1" != "$SHORT2" ] || fail "dedup created same short_id"

echo "→ gallery search"
LIST="$(curl -fsS -b "$JAR" "$BASE/api/v1/images?q=smoke")"
COUNT="$(printf '%s' "$LIST" | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>process.stdout.write(String(JSON.parse(s).data.length)))')"
assert_eq "$COUNT" "2" "gallery search count"

echo "→ batch trash + restore"
BATCH_CODE="$(curl -sS -b "$JAR" -o "$TMP/batch.json" -w '%{http_code}' -X POST "$BASE/api/v1/images/batch" \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d "{\"action\":\"move_to_trash\",\"short_ids\":[\"$SHORT1\"]}")"
assert_eq "$BATCH_CODE" "200" "batch trash"
assert_eq "$(cat "$TMP/batch.json" | json data.processed)" "1" "batch processed"
TRASH_COUNT="$(curl -fsS -b "$JAR" "$BASE/api/v1/trash/images" | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>process.stdout.write(String(JSON.parse(s).data.length)))')"
assert_eq "$TRASH_COUNT" "1" "trash count"
RESTORE_CODE="$(curl -sS -b "$JAR" -o "$TMP/restore.json" -w '%{http_code}' -X POST "$BASE/api/v1/trash/images/$SHORT1/restore" \
  -H "X-CSRF-Token: $CSRF")"
assert_eq "$RESTORE_CODE" "200" "restore status"

echo "→ album + password share"
ALBUM_CODE="$(curl -sS -b "$JAR" -o "$TMP/album.json" -w '%{http_code}' -X POST "$BASE/api/v1/albums" \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d '{"name":"Smoke Album","visibility":"private"}')"
assert_eq "$ALBUM_CODE" "201" "album create"
ALBUM_ID="$(cat "$TMP/album.json" | json data.short_id)"
curl -fsS -b "$JAR" -X POST "$BASE/api/v1/images/batch" \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d "{\"action\":\"assign_album\",\"short_ids\":[\"$SHORT2\"],\"album_id\":\"$ALBUM_ID\"}" >/dev/null
curl -fsS -b "$JAR" -X PATCH "$BASE/api/v1/albums/$ALBUM_ID" \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d '{"share":{"enabled":true,"password":"smoke-pass"}}' >"$TMP/album_share.json"
SHARE_CODE="$(cat "$TMP/album_share.json" | json data.share_code)"
[ -n "$SHARE_CODE" ] || fail "missing share_code"
curl -fsS -c "$SHARE_JAR" -X POST "$BASE/api/v1/shares/$SHARE_CODE/unlock" \
  -H 'Content-Type: application/json' -d '{"password":"smoke-pass"}' >/dev/null
SHARE_COUNT="$(curl -fsS -b "$SHARE_JAR" "$BASE/api/v1/shares/$SHARE_CODE/images" | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>process.stdout.write(String(JSON.parse(s).data.length)))')"
assert_eq "$SHARE_COUNT" "1" "share images count"

echo "→ delivery + security headers"
curl -fsS -D "$TMP/pub.h" -o "$TMP/pub.bin" "$BASE/i/$SHORT1/$SLUG1"
grep -qi '^X-Content-Type-Options: nosniff' "$TMP/pub.h" || fail "missing nosniff"
grep -qi "Content-Security-Policy: default-src 'none'" "$TMP/pub.h" || fail "missing CSP"
grep -qi '^Cache-Control: public, max-age=300, must-revalidate' "$TMP/pub.h" || fail "missing short revalidating public cache"
grep -qi '^ETag:' "$TMP/pub.h" || fail "missing ETag"
# Private image: set private, anonymous denied, signed URL allowed.
curl -fsS -b "$JAR" -X PATCH "$BASE/api/v1/images/$SHORT1" \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d '{"visibility":"private"}' >/dev/null
PRIV_CODE="$(curl -sS -o /dev/null -w '%{http_code}' "$BASE/i/$SHORT1/$SLUG1")"
assert_eq "$PRIV_CODE" "404" "private anonymous delivery"
SIGN_CODE="$(curl -sS -b "$JAR" -o "$TMP/sign.json" -w '%{http_code}' -X POST "$BASE/api/v1/images/$SHORT1/sign" \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d '{"variant":"thumb"}')"
assert_eq "$SIGN_CODE" "200" "sign status"
SIGNED_URL="$(cat "$TMP/sign.json" | json data.url)"
curl -fsS -o /dev/null "$SIGNED_URL" || fail "signed URL download failed"

echo "→ permanent delete + quota release"
DEL_CODE="$(curl -sS -b "$JAR" -o /dev/null -w '%{http_code}' -X DELETE "$BASE/api/v1/images/$SHORT1?permanent=true" \
  -H "X-CSRF-Token: $CSRF")"
assert_eq "$DEL_CODE" "204" "permanent delete"
USED="$(curl -fsS -b "$JAR" "$BASE/api/v1/auth/me" | json data.used_bytes)"
[ "$USED" != "0" ] || fail "quota release left used_bytes=0 unexpectedly"

echo "✓ smoke passed"
