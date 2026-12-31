#!/usr/bin/env bash
# Coverage gate: core packages >= 75%, overall internal backend >= 60%.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT/apps/server"
# shellcheck disable=SC1091
source "$ROOT/scripts/bootstrap/env.sh"

profile="$(mktemp -t scenery-cover.XXXXXX)"
trap 'rm -f "$profile"' EXIT

go test -p 2 -coverpkg=./internal/... -coverprofile="$profile" ./... >/tmp/scenery-coverage-tests.log 2>&1 || {
  cat /tmp/scenery-coverage-tests.log >&2
  exit 1
}

node - "$profile" <<'NODE'
const fs = require("fs");
const profile = process.argv[2];
const lines = fs.readFileSync(profile, "utf8").split("\n");
// Cover profiles from multiple test binaries repeat blocks; keep the max.
const blocks = new Map();
for (const line of lines) {
  if (!line.startsWith("scenery/")) continue;
  const [key, stmts, count] = line.split(" ");
  const s = Number(stmts), c = Number(count);
  const prev = blocks.get(key);
  if (!prev) blocks.set(key, { s, c });
  else if (c > prev.c) prev.c = c;
}
const pkgs = {};
let total = 0, totalCovered = 0;
for (const [key, v] of blocks) {
  const m = key.match(/^scenery\/server\/(internal\/[^/]+)\//);
  if (!m) continue;
  const pkg = m[1];
  pkgs[pkg] = pkgs[pkg] || { s: 0, c: 0 };
  pkgs[pkg].s += v.s;
  if (v.c > 0) pkgs[pkg].c += v.s;
  total += v.s;
  if (v.c > 0) totalCovered += v.s;
}
const pct = (c, s) => (s ? (100 * c) / s : 0);
const core = ["internal/image", "internal/auth", "internal/storage", "internal/vipsengine"];
let failed = false;
for (const pkg of Object.keys(pkgs).sort()) {
  console.log(`${pkg.padEnd(22)} ${pct(pkgs[pkg].c, pkgs[pkg].s).toFixed(1)}%`);
}
const overall = pct(totalCovered, total);
console.log(`TOTAL                  ${overall.toFixed(1)}% (threshold 60%)`);
if (overall < 60) failed = true;
for (const pkg of core) {
  const v = pkgs[pkg] || { s: 0, c: 0 };
  const p = pct(v.c, v.s);
  const ok = p >= 75;
  console.log(`CORE ${pkg.padEnd(17)} ${p.toFixed(1)}% (threshold 75%) ${ok ? "PASS" : "FAIL"}`);
  if (!ok) failed = true;
}
if (failed) {
  console.error("\nCoverage gate failed.");
  process.exit(1);
}
console.log("\nCoverage gate passed.");
NODE
