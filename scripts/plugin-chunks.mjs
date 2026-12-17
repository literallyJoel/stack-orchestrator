#!/usr/bin/env node
// Runs after a plugin's Vite build, from the plugin's folder:
//
//   node ../../scripts/plugin-chunks.mjs
//
// It turns the build into the bundle the app loads (docs/plugins/ui-sdk.md):
// the CSS becomes one style.css whose selectors apply only inside the
// plugin's data-plugin containers, each file is renamed to its SHA-256, and
// chunks.json maps each file's stable name to that hash.
import { createHash } from "node:crypto";
import { readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import postcss from "postcss";
import path from "node:path";
import { pathToFileURL } from "node:url";

/**
 * Prefixes every selector with :where([data-plugin="<id>"]), which adds no
 * specificity, so the plugin's utilities rank with the app's own. Keyframe
 * steps are not selectors.
 */
export function scopeCSS(css, id) {
  const container = `:where([data-plugin="${id}"])`;
  return postcss([{
    postcssPlugin: "plugin-scope",
    Once(root) {
      root.walkRules((rule) => {
        if (rule.parent.type === "atrule" && rule.parent.name.endsWith("keyframes")) return;
        rule.selectors = rule.selectors.map((selector) => `${container} ${selector}`);
      });
    },
  }]).process(css, { from: undefined }).css;
}

/**
 * Takes a build's files by name and returns the bundle's: the CSS as one
 * scoped style.css, every file under its SHA-256, and chunks.json.
 */
export function bundle(files, id) {
  const css = Object.keys(files).filter((name) => name.endsWith(".css")).sort();
  const named = Object.fromEntries(Object.entries(files).filter(([name]) => !css.includes(name)));
  named["style.css"] = scopeCSS(css.map((name) => files[name].toString()).join("\n"), id);

  const out = Object.create(null);
  const chunks = Object.create(null);
  for (const [name, content] of Object.entries(named)) {
    const hash = createHash("sha256").update(content).digest("hex");
    out[hash] = content;
    chunks[name] = hash;
  }
  out["chunks.json"] = `${JSON.stringify(chunks, null, 2)}\n`;
  return out;
}

export function packageUI(directory) {
  const { id } = JSON.parse(readFileSync(path.join(directory, "plugin.json"), "utf8"));
  if (typeof id !== "string" || !id) throw new Error("plugin.json needs a plugin id");
  const dist = path.join(directory, "ui", "dist");
  const files = Object.create(null);
  for (const entry of readdirSync(dist, { withFileTypes: true })) {
    // Each chunk is served by its file name. Nested assets are unreachable.
    if (!entry.isFile()) throw new Error(`${entry.name}: plugin build output must be flat`);
    files[entry.name] = readFileSync(path.join(dist, entry.name));
  }

  const output = bundle(files, id);
  for (const [name, content] of Object.entries(output)) {
    writeFileSync(path.join(dist, name), content);
  }
  for (const name of Object.keys(files)) {
    if (!Object.hasOwn(output, name)) rmSync(path.join(dist, name));
  }
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) packageUI(process.cwd());
