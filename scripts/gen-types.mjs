#!/usr/bin/env node
// Generates TypeScript types from the OpenAPI contract (single source of truth).
// Usage: node scripts/gen-types.mjs   (via `make gen-types`)
import { execSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import path from "node:path";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const pkg = path.join(root, "packages", "api-contract");

execSync("pnpm exec openapi-typescript openapi.yaml -o src/schema.d.ts", {
  cwd: pkg,
  stdio: "inherit",
});
console.log("✓ generated packages/api-contract/src/schema.d.ts");
