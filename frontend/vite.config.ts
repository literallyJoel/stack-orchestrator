import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import wails from "@wailsio/runtime/plugins/vite";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.dirname(fileURLToPath(import.meta.url));

// Wails' dev server proxies to this port; keep it fixed and strict so a stale
// server on another port cannot silently take over.
const port = Number(process.env.WAILS_VITE_PORT) || 9245;

export default defineConfig({
  test: {
    setupFiles: ["./src/test/setup.ts"],
    // The Wails runtime warns once per test file that it has no desktop webview.
    onConsoleLog: (log) => !log.includes("Browser Environment Detected"),
  },
  server: {
    host: "127.0.0.1",
    port,
    strictPort: true,
  },
  plugins: [tailwindcss(), react(), wails("./bindings")],
  resolve: {
    alias: {
      "@": path.resolve(root, "src"),
    },
  },
});
