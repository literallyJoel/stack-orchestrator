import { readdirSync } from "node:fs";
import { createRequire } from "node:module";
import { defineConfig } from "vitest/config";
import type { Plugin } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import wails from "@wailsio/runtime/plugins/vite";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.dirname(fileURLToPath(import.meta.url));
const require = createRequire(import.meta.url);

// Wails' dev server proxies to this port; keep it fixed and strict so a stale
// server on another port cannot silently take over.
const port = Number(process.env.WAILS_VITE_PORT) || 9245;

// The bindings' service modules, as the app imports them.
const services = /^(?:\.\.\/)+bindings\/github\.com\/literallyJoel\/stack-orchestrator\/internal\/desktop\/(\w+service)$/;

// The modules plugins import from fixed URLs, /<name>.js (docs/plugins/ui-sdk.md,
// "Loading"). Each is a build entry, so it shares the app's chunks: one React,
// and the SDK's state is the app's.
const commonJS: Record<string, string> = { "sdk/react": "react", "sdk/react-dom": "react-dom", "sdk/react-jsx-runtime": "react/jsx-runtime" };
const ui = path.resolve(root, "src/components/ui");
const sdk: Record<string, string> = {
  ...Object.fromEntries(Object.keys(commonJS).map((name) => [name, name])),
  "sdk/ui-sdk": path.resolve(root, "src/sdk/index.ts"),
  ...Object.fromEntries(readdirSync(ui).map((file) => [`sdk/bandstand/${path.parse(file).name}`, path.join(ui, file)])),
};

// React is CommonJS, so an entry that only says `export * from "react"`
// exports just its default: each entry names the package's exports instead.
function commonJSEntries(): Plugin {
  return {
    name: "sdk-commonjs-entries",
    resolveId: (id) => (Object.hasOwn(commonJS, id) ? `\0${id}` : null),
    load(id) {
      const pkg = id.startsWith("\0") && commonJS[id.slice(1)];
      if (!pkg) return null;
      const names = Object.keys(require(pkg)).filter((name) => name !== "default");
      return `import m from "${pkg}";\nexport default m;\nexport const { ${names.join(", ")} } = m;\n`;
    },
  };
}

// The dev server has no SDK entries, so plugins' imports of their fixed URLs
// get modules that re-export what the app itself loads: one React, and the
// SDK's state is the app's, as in a build. A redirect would do, but the
// desktop WebView's wails:// scheme does not follow redirects.
function sdkInDev(): Plugin {
  const target = (name: string) => commonJS[name] ? `/@id/__x00__${name}` : `/${path.relative(root, sdk[name]).split(path.sep).join("/")}`;
  return {
    name: "sdk-in-dev",
    apply: "serve",
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const name = req.url?.match(/^\/(sdk\/[\w/-]+)\.js(?:\?|$)/)?.[1];
        if (!name || !Object.hasOwn(sdk, name)) return next();
        const from = JSON.stringify(target(name));
        res.writeHead(200, { "Content-Type": "text/javascript", "Cache-Control": "no-cache" });
        res.end(`export * from ${from};\n${commonJS[name] ? `export { default } from ${from};\n` : ""}`);
      });
    },
  };
}

// "web" builds the app for a browser: the services go over a WebSocket and
// lib/host uses the browser instead of the Wails runtime.
export default defineConfig(({ mode }) => {
  const web = mode === "web";
  return {
    test: {
      // The web plugin's UI is tested against the real SDK and Bandstand, which
      // its bundle imports from /sdk/ URLs.
      alias: [
        { find: "@stack-orchestrator/ui-sdk", replacement: path.resolve(root, "src/sdk/index.ts") },
        { find: /^\/sdk\/bandstand\/(.+)\.js$/, replacement: `${ui}/$1.tsx` },
      ],
      setupFiles: ["./src/test/setup.ts"],
      // The Wails runtime warns once per test file that it has no desktop webview.
      onConsoleLog: (log) => !log.includes("Browser Environment Detected"),
    },
    server: {
      host: "127.0.0.1",
      port,
      strictPort: true,
      // The tests read the web plugin's UI, next to the frontend.
      fs: { allow: [path.resolve(root, "..")] },
    },
    plugins: [tailwindcss(), react(), commonJSEntries(), sdkInDev(), ...(web ? [] : [wails("./bindings")])],
    build: {
      outDir: web ? "dist-web" : "dist",
      rolldownOptions: {
        input: { index: path.resolve(root, "index.html"), ...sdk },
        // Keep the SDK entries' exports, which the app itself does not import.
        preserveEntrySignatures: "strict",
        output: {
          // Each SDK entry has a stable URL. Group their shared dependencies so
          // opening the workspace doesn't fetch a separate file per control.
          codeSplitting: { groups: [{ name: "shared", minShareCount: 2 }] },
          entryFileNames: (chunk) => (chunk.name in sdk ? "[name].js" : "assets/[name]-[hash].js"),
        },
      },
    },
    resolve: {
      // Plugin sources outside frontend/ must share the app's React.
      dedupe: ["react", "react-dom"],
      alias: [
        ...(web ? [
          { find: services, replacement: path.resolve(root, "src/web/services/$1") },
          { find: "@/lib/host", replacement: path.resolve(root, "src/web/host.web.ts") },
        ] : []),
        { find: "@", replacement: path.resolve(root, "src") },
      ],
    },
  };
});
