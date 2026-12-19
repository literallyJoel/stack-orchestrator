import { describe, expect, it } from "vitest";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { bundle, packageUI, scopeCSS } from "@stack-orchestrator/plugin-ui/chunks";

async function sha256(text: string) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

describe("plugin-chunks", () => {
  it("scopes every selector to the plugin's containers, except keyframe steps", () => {
    const css = scopeCSS(
      "@layer utilities{.p-2,.m-1{padding:8px}.dark\\:p-3:where(.dark,.dark *){padding:12px}}@keyframes spin{to{rotate:1turn}}",
      "hello",
    );
    expect(css).toContain(':where([data-plugin="hello"]) .p-2,:where([data-plugin="hello"]) .m-1{');
    expect(css).toContain(':where([data-plugin="hello"]) .dark\\:p-3:where(.dark,.dark *){');
    expect(css).toContain("@keyframes spin{to{");
  });

  it("names each file by its SHA-256 and lists the stable names in chunks.json", async () => {
    const files = { "Badge.js": 'import { label } from "./label.js";', "label.js": "export const label = 1;", "Badge.css": ".p-2{padding:8px}" };
    const out = bundle(files, "hello");

    const chunks = JSON.parse(out["chunks.json"]);
    expect(Object.keys(chunks).sort()).toEqual(["Badge.js", "label.js", "style.css"]);
    for (const [name, hash] of Object.entries<string>(chunks)) {
      expect(await sha256(out[hash].toString())).toBe(hash);
      if (name !== "style.css") expect(out[hash]).toBe(files[name as keyof typeof files]);
    }
    expect(out[chunks["style.css"]]).toContain(':where([data-plugin="hello"]) .p-2');
    expect(Object.keys(out)).toHaveLength(4);
  });

  it("gives a bundle without CSS an empty style.css, so the app can always load it", () => {
    const out = bundle({ "Badge.js": "export default 1;" }, "hello");
    expect(out[JSON.parse(out["chunks.json"])["style.css"]]).toBe("");
  });
});

it("keeps build inputs on validation failure and scopes the completed bundle to its manifest", () => {
  const dir = mkdtempSync(join(tmpdir(), "plugin-ui-"));
  try {
    const dist = join(dir, "ui", "dist");
    mkdirSync(join(dist, "nested"), { recursive: true });
    writeFileSync(join(dir, "plugin.json"), JSON.stringify({ id: "preview" }));
    writeFileSync(join(dist, "card.css"), ".title{color:red}");
    expect(() => packageUI(dir)).toThrow(/flat/);
    expect(readFileSync(join(dist, "card.css"), "utf8")).toBe(".title{color:red}");
    rmSync(join(dist, "nested"), { recursive: true });
    packageUI(dir);
    const chunks = JSON.parse(readFileSync(join(dist, "chunks.json"), "utf8"));
    expect(readFileSync(join(dist, chunks["style.css"]), "utf8")).toContain('[data-plugin="preview"]');
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
