#!/usr/bin/env node
// Post-build contract check for the Vite SPA output.
//
// Go's internal/webui serves dist/index.html for extensionless navigation
// routes and dist/* files for assets, so a missing entry document, a broken
// asset reference or a leftover Next.js artifact would only surface at
// runtime. Fail the web build early instead.
import fs from "node:fs";
import path from "node:path";

const webRoot = path.resolve(import.meta.dirname, "..");
const dist = path.join(webRoot, "dist");
const pkg = JSON.parse(fs.readFileSync(path.join(webRoot, "package.json"), "utf8"));

let failed = 0;
const ok = (cond, msg) => {
  if (cond) console.log(`✓ ${msg}`);
  else {
    console.error(`✗ ${msg}`);
    failed++;
  }
};

const indexHtmlPath = path.join(dist, "index.html");
ok(fs.existsSync(indexHtmlPath), "dist/index.html exists");
const indexHtml = fs.existsSync(indexHtmlPath)
  ? fs.readFileSync(indexHtmlPath, "utf8")
  : "";
ok(/<div id="root"><\/div>/.test(indexHtml), "dist/index.html has SPA root mount");
ok(/<title>Scenery<\/title>/.test(indexHtml), "dist/index.html sets document title");
ok(
  /<script[^>]+type="module"[^>]+src="\/assets\/[^"]+\.js"/.test(indexHtml),
  "dist/index.html references a hashed entry script",
);
ok(
  /<link[^>]+rel="stylesheet"[^>]+href="\/assets\/[^"]+\.css"|<link[^>]+href="\/assets\/[^"]+\.css"[^>]+rel="stylesheet"/.test(
    indexHtml,
  ),
  "dist/index.html references a hashed stylesheet",
);
ok(indexHtml.includes("scenery-theme"), "dist/index.html includes first-paint theme script");
ok(!indexHtml.includes("<!-- scenery-theme-script -->"), "theme script placeholder was replaced");

const assetRefs = [...indexHtml.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map(
  (m) => m[1],
);
for (const ref of assetRefs) {
  ok(fs.existsSync(path.join(dist, ref)), `index.html asset exists: dist${ref}`);
}

const assetsDir = path.join(dist, "assets");
ok(fs.existsSync(assetsDir) && fs.statSync(assetsDir).isDirectory(), "dist/assets exists");
const assets = fs.existsSync(assetsDir) ? fs.readdirSync(assetsDir) : [];
const jsAssets = assets.filter((f) => f.endsWith(".js"));
const cssAssets = assets.filter((f) => f.endsWith(".css"));
ok(jsAssets.length > 1, `route-level code splitting produced ${jsAssets.length} JS chunks`);
ok(cssAssets.length >= 1, `hashed stylesheet emitted (${cssAssets.length} CSS file)`);
ok(
  assets.some((f) => /^index-.*\.js$/.test(f)),
  "hashed entry chunk present in dist/assets",
);

ok(fs.existsSync(path.join(dist, "demo")), "public/demo assets copied to dist/demo");
ok(!fs.existsSync(path.join(dist, "_next")), "no Next.js _next artifacts in dist");
ok(
  !fs.readdirSync(dist).some((f) => /\.html$/.test(f) && f !== "index.html"),
  "dist contains only the SPA index.html (no per-route exports)",
);

const pkgDeps = { ...(pkg.dependencies ?? {}), ...(pkg.devDependencies ?? {}) };
ok(!("next" in pkgDeps), "package.json no longer depends on next");
ok(!("eslint-config-next" in pkgDeps), "package.json no longer depends on eslint-config-next");
ok("react-router-dom" in pkgDeps, "package.json depends on react-router-dom v7");
ok("vite" in pkgDeps, "package.json depends on vite");
ok(!fs.existsSync(path.join(webRoot, "next.config.ts")), "next.config.ts removed");
ok(!fs.existsSync(path.join(webRoot, "next-env.d.ts")), "next-env.d.ts removed");
ok(fs.existsSync(path.join(webRoot, "vite.config.ts")), "vite.config.ts exists");

function walk(dir) {
  const out = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) out.push(...walk(full));
    else out.push(full);
  }
  return out;
}
const srcFiles = walk(path.join(webRoot, "src")).filter(
  (f) => f.endsWith(".ts") || f.endsWith(".tsx"),
);
const nextImports = srcFiles.filter((f) =>
  /(?:from\s+["']next\/(?:link|navigation|font|image)|["']use client["'])/.test(
    fs.readFileSync(f, "utf8"),
  ),
);
ok(nextImports.length === 0, "no Next.js imports or use client directives in src");

if (failed) {
  console.error(`\ncheck-build failed: ${failed} check(s)`);
  process.exit(1);
}
console.log("check-build passed.");
