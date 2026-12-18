import { expect, it } from "vitest";
import { parseNotes } from "./releaseNotes";

it("groups release-please changes and drops commit links", () => {
  const body = [
    "## [1.2.0](https://github.com/org/repo/compare/v1...v2) (2026-12-15)",
    "### ⚠ BREAKING CHANGES", "", "* **api:** Retire the old endpoint",
    "### Features", "* **web:** Manage updates ([#42](https://github.com/org/repo/pull/42)) ([abc1234](https://github.com/org/repo/commit/abc1234))",
    "### Bug Fixes", "* Restore the `name` field", "  after restarting",
  ].join("\r\n");
  expect(parseNotes(body)).toEqual([
    { label: "Breaking changes", entries: [{ scope: "api", subject: "Retire the old endpoint" }] },
    { label: "Features", entries: [{ scope: "web", subject: "Manage updates", pr: { number: "42", url: "https://github.com/org/repo/pull/42" } }] },
    { label: "Fixes", entries: [{ subject: "Restore the name field after restarting" }] },
  ]);
});

it("shows readable text for generated or unrecognised notes and no content for an empty release", () => {
  const body = "## What's Changed\n* **First** by @joel in [#14](https://github.com/org/r/pull/14)\n\n**Full Changelog**: [compare](https://example.test)";
  expect(parseNotes(body)).toEqual([{ label: "", entries: [{ subject: "What's Changed\nFirst by @joel in #14\n\nFull Changelog: compare" }] }]);
  expect(parseNotes("## 1.2.0 (2026-12-15)\n\n")).toEqual([]);
});

it("never turns arbitrary URLs in release text into actions", () => {
  const [group] = parseNotes("### Features\n* Better [links](file:///tmp/test) ([#12](https://example.test/pull/12))");
  expect(group.entries[0].pr).toBeUndefined();
  expect(group.entries[0].subject).toBe("Better links (#12)");
});
