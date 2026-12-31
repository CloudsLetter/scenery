#!/usr/bin/env bash
# Run on a Docker-enabled host to verify image build, compose startup and Helm rendering.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

echo "→ docker build"
docker build -f deploy/docker/Dockerfile -t scenery:verify .

echo "→ compose up"
docker compose -f deploy/compose/docker-compose.yml up -d --build
trap 'docker compose -f deploy/compose/docker-compose.yml down -v >/dev/null 2>&1 || true' EXIT

for _ in $(seq 1 60); do
  if curl -fsS http://127.0.0.1:8080/api/v1/system/bootstrap >/dev/null 2>&1; then
    echo "✓ bootstrap probe reachable"
    break
  fi
  sleep 1
done
curl -fsS http://127.0.0.1:8080/api/v1/system/bootstrap | grep -q '"setup_completed"' \
  || { echo "✗ bootstrap response unexpected" >&2; exit 1; }

curl -fsS http://127.0.0.1:8080/ | grep -qi '<html' \
  || { echo "✗ embedded frontend not served at /" >&2; exit 1; }
echo "✓ frontend served by Go at /"

curl -fsS -o /dev/null -w '%{http_code}' http://127.0.0.1:8080/gallery | grep -q 200 \
  || { echo "✗ extensionless route /gallery not served" >&2; exit 1; }
echo "✓ extensionless route /gallery served"

if command -v helm >/dev/null 2>&1; then
  echo "→ helm template"
  helm template scenery deploy/helm/scenery >/dev/null
  echo "✓ helm template renders"
else
  echo "! helm not installed; skipping helm template"
fi
echo "✓ host-verify passed"
