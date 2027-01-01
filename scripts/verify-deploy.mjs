#!/usr/bin/env node
// Static validation of the deployment deliverables (no Docker required).
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";

const root = path.resolve(import.meta.dirname, "..");
const require = createRequire(import.meta.url);
function loadYaml() {
  try {
    return require("js-yaml");
  } catch {
    const store = path.join(root, "node_modules/.pnpm");
    const dir = fs.existsSync(store) && fs.readdirSync(store).find((d) => d.startsWith("js-yaml@"));
    if (!dir) throw new Error("js-yaml not found; run pnpm install");
    return require(path.join(store, dir, "node_modules/js-yaml"));
  }
}
const yaml = loadYaml();
let failed = 0;
const ok = (cond, msg) => {
  if (cond) console.log(`✓ ${msg}`);
  else {
    console.error(`✗ ${msg}`);
    failed++;
  }
};
const read = (p) => fs.readFileSync(path.join(root, p), "utf8");

// --- Dockerfile -------------------------------------------------------------
const dockerfile = read("deploy/docker/Dockerfile");
const stages = [...dockerfile.matchAll(/^FROM\s+\S+\s+AS\s+(\S+)/gim)].map((m) => m[1]);
ok(stages.length >= 3, `Dockerfile has multi-stage build (${stages.join(" -> ")})`);
ok(/USER\s+scenery/.test(dockerfile), "Dockerfile runs as non-root scenery user");
ok(/VOLUME\s+\["\/data"\]/.test(dockerfile), "Dockerfile declares /data volume");
ok(/ENTRYPOINT\s+\[\s*"\/usr\/local\/bin\/scenery"\s*\]/.test(dockerfile), "Dockerfile ENTRYPOINT is the Go binary (no wrapper script)");
ok(!fs.existsSync(path.join(root, "deploy/docker/entrypoint.sh")), "entrypoint.sh removed: one process, no shell supervisor");
ok(/EXPOSE\s+8080/.test(dockerfile), "Dockerfile exposes the single API port");
ok(!/EXPOSE[^\n]*3000/.test(dockerfile), "Dockerfile exposes no legacy web port");
ok(/libvips-dev/.test(dockerfile), "builder installs libvips-dev");
ok(/libvips42/.test(dockerfile), "runtime installs libvips42");
const ciYml = read(".github/workflows/ci.yml");
const pnpmVersion = (ciYml.match(/corepack prepare pnpm@([^ ]+) --activate/) || [])[1];
ok(Boolean(pnpmVersion), `CI pins pnpm version (${pnpmVersion})`);
ok(Boolean(pnpmVersion) && dockerfile.includes(`corepack prepare pnpm@${pnpmVersion} --activate`), "Dockerfile pins the same pnpm version as CI");
// The frontend is a Vite SPA embedded in the Go binary: shipping Node or a
// separate web server would be dead weight — and the missing Node binary was
// the original CrashLoopBackOff cause.
const runtimeStage = dockerfile.slice(dockerfile.lastIndexOf("AS runtime"));
ok(!/\bnode\b/.test(runtimeStage), "runtime stage carries no Node runtime");
ok(!/\.next\/standalone/.test(dockerfile), "runtime does not copy a Next server");
ok(
  /COPY\s+--from=web\s+\/src\/apps\/web\/dist\s+apps\/server\/internal\/webui\/static/.test(dockerfile),
  "server stage embeds the built SPA dist into the binary",
);
ok(!/\/src\/apps\/web\/out/.test(dockerfile), "Dockerfile no longer copies the legacy Next static export");
for (const line of dockerfile.split("\n")) {
  const m = line.match(/^COPY\s+(.*)$/);
  if (!m || line.includes("--from=")) continue;
  const tokens = m[1].trim().split(/\s+/).filter((t) => !t.startsWith("--"));
  for (const src of tokens.slice(0, -1)) {
    if (src === "." || src.includes("*")) continue;
    ok(fs.existsSync(path.join(root, src)), `Dockerfile COPY source exists: ${src}`);
  }
}
ok(fs.existsSync(path.join(root, ".dockerignore")), ".dockerignore exists");
ok(
  /^apps\/web\/dist\s*$/m.test(read(".dockerignore")),
  ".dockerignore excludes stale local apps/web/dist",
);

// --- Compose ----------------------------------------------------------------
const compose = yaml.load(read("deploy/compose/docker-compose.yml"));
ok(compose && compose.services && compose.services.scenery, "compose defines scenery service");
ok(compose.services.scenery.volumes?.length > 0, "compose scenery mounts a data volume");
ok(!compose.services.scenery.ports?.some((p) => String(p).includes("3000")), "compose exposes only the API port");
ok(!("SCENERY_API_URL" in (compose.services.scenery.environment ?? {})), "compose no longer sets SCENERY_API_URL");
ok(compose.services.postgres?.profiles?.includes("s3-postgres"), "compose postgres profile s3-postgres");
ok(compose.services.minio?.profiles?.includes("s3-postgres"), "compose minio profile s3-postgres");
for (const [name, svc] of Object.entries(compose.services)) {
  for (const v of svc.volumes ?? []) {
    const src = String(v).split(":")[0];
    if (!src.startsWith(".") && !src.startsWith("/")) ok(Boolean(compose.volumes && src in compose.volumes), `compose volume ${src} declared (${name})`);
  }
}

// --- Kubernetes manifests ---------------------------------------------------
const k8sDocs = yaml.loadAll(read("deploy/k8s/manifest.yaml")).filter(Boolean);
const byKind = (k) => k8sDocs.filter((d) => d.kind === k);
ok(byKind("Deployment").length === 1, "k8s has one Deployment");
ok(byKind("Service").length === 1, "k8s has one Service");
ok(byKind("Ingress").length === 1, "k8s has one Ingress");
ok(byKind("PersistentVolumeClaim").length === 1, "k8s has one PVC");
const dep = byKind("Deployment")[0];
const c = dep?.spec?.template?.spec?.containers?.[0];
ok(Boolean(c?.readinessProbe?.httpGet?.path), "k8s deployment has readinessProbe");
ok(c?.readinessProbe?.httpGet?.path === "/api/v1/system/bootstrap", "k8s readinessProbe hits bootstrap");
ok(Boolean(c?.livenessProbe?.httpGet?.path), "k8s deployment has livenessProbe");
ok(Boolean(c?.resources?.limits), "k8s deployment sets resource limits");
ok(dep?.spec?.template?.spec?.securityContext?.runAsNonRoot === true, "k8s runs non-root");
ok(k8sDocs.filter((d) => d.kind !== "Namespace").every((d) => d.metadata?.namespace === "scenery"), "k8s resources share namespace scenery");
ok(Boolean(byKind("ConfigMap")[0]?.data?.SCENERY_PUBLIC_URL), "k8s ConfigMap sets SCENERY_PUBLIC_URL");
const k8sText = read("deploy/k8s/manifest.yaml");
ok(!/SCENERY_API_URL/.test(k8sText), "k8s config no longer sets SCENERY_API_URL");
ok(!/3000/.test(k8sText), "k8s manifest has no legacy web port");
const svc = byKind("Service")[0];
ok(svc?.spec?.ports?.length === 1 && svc.spec.ports[0].port === 8080, "k8s Service exposes only :8080");
const ing = byKind("Ingress")[0];
ok(ing?.spec?.rules?.[0]?.http?.paths?.[0]?.backend?.service?.port?.number === 8080, "k8s Ingress points at :8080");

// --- Helm chart -------------------------------------------------------------
const chart = yaml.load(read("deploy/helm/scenery/Chart.yaml"));
const values = yaml.load(read("deploy/helm/scenery/values.yaml"));
const tpl = read("deploy/helm/scenery/templates/all.yaml");
ok(Boolean(chart.name) && Boolean(chart.version) && Boolean(chart.appVersion), "Chart.yaml has name/version/appVersion");
ok(Boolean(values.image?.repository) && Boolean(values.image?.tag), "values.image repository+tag set");
ok(Boolean(values.service?.apiPort), "values.service.apiPort set");
ok(!("webPort" in (values.service ?? {})), "helm values dropped the legacy web port");
ok(!/webPort/.test(tpl), "helm template has no legacy web port");
ok(!/SCENERY_API_URL/.test(tpl), "helm template no longer sets SCENERY_API_URL");
ok(Boolean(values.persistence?.size), "values.persistence.size set");
ok(Boolean(values.resources?.limits), "values.resources.limits set");
const refs = [...tpl.matchAll(/\.Values\.([A-Za-z0-9_.]+)/g)].map((m) => m[1]);
for (const ref of new Set(refs)) {
  const parts = ref.split(".");
  let cur = values;
  let found = true;
  for (const p of parts) {
    if (cur && typeof cur === "object" && p in cur) cur = cur[p];
    else { found = false; break; }
  }
  ok(found, `helm template ref .Values.${ref} exists in values.yaml`);
}
ok(/kind:\s*Deployment/.test(tpl) && /kind:\s*Service/.test(tpl), "helm templates Deployment + Service");
ok(/readinessProbe/.test(tpl) && /livenessProbe/.test(tpl), "helm templates probes");
ok(/secretKeyRef/.test(tpl), "helm templates inject secret via secretKeyRef");
const releaseYml = read(".github/workflows/release.yml");
const k8sImage = c?.image;
const helmImage = `${values.image.repository}:${values.image.tag}`;
ok(Boolean(k8sImage) && Boolean(helmImage), "k8s and helm image coordinates set");
ok(k8sImage === helmImage, `k8s and helm images match (${k8sImage})`);
ok(releaseYml.includes(values.image.repository), "release workflow pushes the same repository as manifests");
ok(/scenery:latest/.test(releaseYml), "release workflow publishes latest tag");
ok(/platforms:\s*linux\/amd64,linux\/arm64/.test(releaseYml), "release workflow builds amd64+arm64");
ok(!/SCENERY_S3_ENDPOINT/.test(tpl), "helm no longer injects unused SCENERY_S3_ENDPOINT");
ok(/fail "autoscaling\.enabled requires postgresql\.enabled=true/.test(tpl), "helm rejects HPA without PostgreSQL");
ok(/fail "replicaCount > 1 requires postgresql\.enabled=true/.test(tpl), "helm rejects multi-replica SQLite");
ok(/and \.Values\.persistence\.enabled \(not \.Values\.postgresql\.enabled\)/.test(tpl), "helm avoids RWO PVC in PostgreSQL mode");
ok(!/password\s*:/i.test(read("deploy/helm/scenery/values.yaml")), "helm values contain no plaintext password");

// --- Docs & scripts ---------------------------------------------------------
const viteCfg = read("apps/web/vite.config.ts");
ok(fs.existsSync(path.join(root, "apps/web/index.html")), "Vite index.html exists");
ok(/@vitejs\/plugin-react/.test(viteCfg) && /plugins:\s*\[[^\]]*react\(\)/.test(viteCfg), "vite.config uses @vitejs/plugin-react");
ok(/"@"\s*:\s*fileURLToPath\(new URL\("\.\/src"/.test(viteCfg), "vite.config aliases @ to src");
ok(/port:\s*3000/.test(viteCfg), "vite dev server uses port 3000");
ok(
  viteCfg.includes('"^/api(?:/|$)": { target: apiOrigin') &&
    viteCfg.includes('"^/i(?:/|$)": { target: apiOrigin'),
  "vite proxies /api and /i prefixes to the Go API",
);
ok(/outDir:\s*["']dist["']/.test(viteCfg), "vite builds into dist/");
const webPkg = JSON.parse(read("apps/web/package.json"));
const webDeps = { ...(webPkg.dependencies ?? {}), ...(webPkg.devDependencies ?? {}) };
ok(!("next" in webDeps), "web package no longer depends on next");
ok(!("eslint-config-next" in webDeps), "web package no longer depends on eslint-config-next");
ok(/^7\./.test(String(webDeps["react-router-dom"] ?? "").replace(/^[~^]/, "")), "web package uses react-router-dom v7");
ok(Boolean(webDeps.vite), "web package depends on vite");
ok(/vite --port 3000/.test(webPkg.scripts?.dev ?? ""), "web dev script runs vite on port 3000");
ok(
  /vite build && node scripts\/check-build\.mjs/.test(webPkg.scripts?.build ?? ""),
  "web build runs vite build + check-build.mjs",
);
ok(!fs.existsSync(path.join(root, "apps/web/next.config.ts")), "next.config.ts removed");
ok(!fs.existsSync(path.join(root, "apps/web/next-env.d.ts")), "next-env.d.ts removed");
ok(!fs.existsSync(path.join(root, "apps/web/src/app/api/[...path]/route.ts")), "runtime /api proxy route removed (Go serves it)");
ok(!fs.existsSync(path.join(root, "apps/web/src/app/i/[...path]/route.ts")), "runtime /i proxy route removed (Go serves it)");
ok(!fs.existsSync(path.join(root, "apps/web/src/lib/api/proxy.ts")), "frontend proxy helper removed");
ok(!fs.existsSync(path.join(root, "apps/web/scripts/check-export.mjs")), "legacy check-export.mjs removed");
ok(fs.existsSync(path.join(root, "apps/web/scripts/check-build.mjs")), "Vite build contract check exists");
const webuiGo = read("apps/server/internal/webui/webui.go");
ok(fs.existsSync(path.join(root, "apps/server/internal/webui/webui.go")), "Go static hosting handler exists");
ok(/go:embed all:static/.test(webuiGo), "Go embeds the static dist directory");
ok(!/shellRoutes/.test(webuiGo), "Go SPA handler dropped Next shell route map");
ok(/h\.write\(w, r, "index\.html"\)/.test(webuiGo), "Go falls back to index.html for navigation routes");
ok(!/404\.html/.test(webuiGo), "Go no longer serves an exported 404.html");
ok(/HasPrefix\(name, "assets\/"\)/.test(webuiGo), "Go long-caches hashed assets");
ok(/r\.NotFound\(webui\.New/.test(read("apps/server/internal/server/server.go")), "Go serves the frontend as its NotFound route");
ok(/HorizontalPodAutoscaler/.test(tpl), "helm chart supports HPA template");
ok(/ingress\.tls/.test(tpl), "helm ingress supports TLS");
ok(/RollingUpdate/.test(tpl), "helm strategy switches with postgresql.enabled");
if (fs.existsSync(path.join(root, "docs"))) {
  ok(fs.existsSync(path.join(root, "docs/DEPLOYMENT.md")), "docs/DEPLOYMENT.md exists");
} else {
  console.log("· docs/ not present in this checkout (documentation is kept local); skipping docs checks");
}
ok(fs.existsSync(path.join(root, "scripts/host-verify.sh")), "scripts/host-verify.sh exists");

if (failed) {
  console.error(`\nverify-deploy failed: ${failed} check(s)`);
  process.exit(1);
}
console.log("\nverify-deploy passed.");
