/// <reference types="vitest/config" />
import { existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";

import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

// The Wails shell (cmd/frostmail-wails) embeds dist/ and serves it at
// wails://localhost/, with mail parts under /mailpart/ (assets.go). Each
// build empties dist/, so no file of an earlier build is embedded, and puts
// dist/.gitkeep back: the Go package embeds the directory, and compiles
// before the first build only while the directory holds a file.
function keepDist(): Plugin {
  return {
    name: "frostmail-keep-dist",
    apply: "build",
    closeBundle() {
      writeFileSync("dist/.gitkeep", "");
    },
  };
}

// Chunk modules tell us which JS shipped, and asset origins catch the font
// files. Tailwind's CSS is inlined by its plugin; it leaves a version banner.
function licenceNotices(): Plugin {
  return {
    name: "frostmail-licence-notices",
    apply: "build",
    generateBundle(_, bundle) {
      const origins = new Set<string>();
      const viteRequire = createRequire(import.meta.resolve("vite/package.json"));
      for (const output of Object.values(bundle)) {
        if (output.type === "chunk") {
          for (const id of output.moduleIds) {
            // These virtual IDs contain runtime JS, not just build-time code.
            if (id === "\0vite/modulepreload-polyfill.js") origins.add("node_modules/vite/LICENSE.md");
            else if (id === "\0rolldown/runtime.js") origins.add(viteRequire.resolve("rolldown"));
            else origins.add(id);
          }
        } else {
          for (const source of output.originalFileNames) origins.add(source);
          if (output.fileName.endsWith(".css") && /\/\*! tailwindcss v/.test(String(output.source))) {
            origins.add("node_modules/tailwindcss/index.css");
          }
        }
      }
      const seen = new Set<string>();
      for (const id of origins) {
        if (id.startsWith("\0") || !id.split("/").includes("node_modules")) continue;
        let dir = dirname(id);
        for (;;) {
          const manifest = join(dir, "package.json");
          if (existsSync(manifest)) {
            const { name, version } = JSON.parse(readFileSync(manifest, "utf8"));
            if (name && version) {
              const key = `${name}@${version}`;
              if (seen.has(key)) break;
              // This tarball omits the upstream licence. No version wildcard.
              const texts = key === "@wailsio/runtime@3.2.0" ? "licences/wails-runtime-3.2.0" : dir;
              const files = readdirSync(texts, { withFileTypes: true })
                .filter(
                  (entry) =>
                    entry.isFile() &&
                    /^(licen[cs]e|copying|notice|patents|third-party-licen[cs]e)([._-].*)?$/i.test(entry.name),
                )
                .map((entry) => ({ name: entry.name, text: readFileSync(join(texts, entry.name), "utf8") }));
              if (!files.some((file) => /^(licen[cs]e|copying)/i.test(file.name) && file.text.trim())) {
                this.error(`${key}: no licence text`);
              }
              if (key === "linkifyjs@4.3.3") {
                // The tarball's LICENSE omits the attribution for its adapted stringToArray.
                const name = "NOTICE-core-js";
                const text = readFileSync(join("licences/linkifyjs-4.3.3", name), "utf8");
                if (!text.trim()) this.error(`${key}: empty ${name}`);
                files.push({ name, text });
              }
              for (const file of files) {
                this.emitFile({ type: "asset", fileName: `licenses/npm/${key}/${file.name}`, source: file.text });
              }
              seen.add(key);
              break;
            }
          }
          if (dir.endsWith("node_modules") || dirname(dir) === dir) this.error(`${id}: no npm package manifest`);
          dir = dirname(dir);
        }
      }
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), licenceNotices(), keepDist()],
  clearScreen: false,
  server: { host: "127.0.0.1", port: 5173, strictPort: true },
  build: { target: "es2022", emptyOutDir: true },
  test: {
    environment: "happy-dom",
    // Tests read dates in UTC wherever they run (CI already does).
    env: { TZ: "UTC" },
    // Room for the integration tests' longer waits (src/testing/setup.ts).
    testTimeout: 20_000,
    include: ["src/**/*.test.{ts,tsx}"],
    setupFiles: ["src/testing/setup.ts"],
  },
});
