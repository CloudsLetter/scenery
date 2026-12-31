#!/usr/bin/env node
// Post-build contract check for the static export.
//
// The Go binary (apps/server/internal/webui) serves `out/` by name: routes are
// mapped to `<route>.html`, dynamic detail routes fall back to an exported
// shell, and client-side navigation fetches `<route>.txt`. A rename on either
// side would therefore only surface as a runtime 404, so this check fails the
// web build instead. Shell file names are read from webui.go, which stays the
// single source of truth.
import fs from "node:fs";
import path from "node:path";

const webRoot = path.resolve(import.meta.dirname, "..");
const repoRoot = path.resolve(webRoot, "../..");
const out = path.join(webRoot, "out");

let failed = 0;
const ok = (cond, msg) => {
  if (cond) console.log(`✓ ${msg}`);
  else {
    console.error(`✗ ${msg}`);
    failed++;
  };
};

ok(fs.existsSync(path.join(out, "index.html")), "out/index.html exists");
ok(fs.existsSync(path.join(out, "404.html")), "out/404.html exists");
ok(fs.existsSync(path.join(out, "gallery.html")), "out/gallery.html exists (extensionless route)");
ok(fs.existsSync(path.join(out, "gallery.txt")), "out/gallery.txt exists (RSC payload)");

const webui = fs.readFileSync(
  path.join(repoRoot, "apps/server/internal/webui/webui.go"),
  "utf8",
);
const shells = [...webui.matchAll(/"(\/[a-z]+\/)":\s*"([^"]+\.html)"/g)].map((m) => m[2]);
ok(shells.length > 0, `webui.go declares ${shells.length} dynamic shell route(s)`);
for (const shell of shells) {
  ok(fs.existsSync(path.join(out, shell)), `shell exported: out/${shell}`);
  const payload = shell.replace(/\.html$/, ".txt");
  ok(fs.existsSync(path.join(out, payload)), `shell payload exported: out/${payload}`);
}

if (failed) {
  console.error(`\ncheck-export failed: ${failed} check(s)`);
  process.exit(1);
}
console.log("check-export passed.");
