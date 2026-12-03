/// <reference types="vitest/config" />
import { writeFileSync } from "node:fs";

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

export default defineConfig({
  plugins: [react(), tailwindcss(), keepDist()],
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
