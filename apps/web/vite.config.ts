import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";
import { themeScript } from "./src/lib/theme/theme-script.ts";

/** Injects the first-paint theme script into index.html (CSP keeps 'unsafe-inline' for scripts). */
function themeScriptPlugin(): Plugin {
  return {
    name: "scenery-theme-script",
    transformIndexHtml: {
      order: "pre",
      handler(html) {
        return html.replace(
          "<!-- scenery-theme-script -->",
          `<script>${themeScript}</script>`,
        );
      },
    },
  };
}

const apiOrigin = (process.env.SCENERY_API_URL ?? "http://127.0.0.1:8080").replace(
  /\/+$/,
  "",
);

export default defineConfig({
  plugins: [react(), themeScriptPlugin()],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  server: {
    port: 3000,
    strictPort: true,
    proxy: {
      // Regex keys keep /image/* and /icons/* on the SPA router, matching
      // only the /api and /i prefixes (same scope as the old Next rewrites).
      "^/api(?:/|$)": { target: apiOrigin, changeOrigin: true },
      "^/i(?:/|$)": { target: apiOrigin, changeOrigin: true },
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
  },
});
