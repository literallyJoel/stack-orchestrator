import { describe, expect, it } from "vitest";

// Each file's text, read at build time so the test needs no Node file APIs.
const sources = import.meta.glob("/src/**/*.{ts,tsx}", {
  query: "?raw",
  import: "default",
  eager: true,
}) as Record<string, string>;

const self = "/src/lib/host.test.ts";

// Only these files may touch the Wails runtime or the generated bindings.
// The web build's generated services take their types from the bindings.
const boundaries = [
  { name: "@wailsio/runtime", allowed: "/src/lib/host.ts", pattern: /["']@wailsio\/runtime/ },
  { name: "bindings/", allowed: "/src/lib/api.ts", generated: "/src/web/services/", pattern: /["'](?:\.{1,2}\/)+bindings\// },
];

describe("host boundary", () => {
  for (const { name, allowed, generated, pattern } of boundaries) {
    it(`imports ${name} only from ${allowed}`, () => {
      expect(sources).toHaveProperty([allowed]);
      const offenders = Object.keys(sources).filter(
        (path) => path !== allowed && path !== self && !(generated && path.startsWith(generated)) && pattern.test(sources[path]),
      );
      expect(offenders).toEqual([]);
    });
  }
});
