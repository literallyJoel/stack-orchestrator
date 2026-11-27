import { describe, expect, it } from "vitest";
import cases from "../../../internal/config/testdata/tags.json";
import { groupedTagRows, matchesTags, tagOptions, tagPaths } from "./tags";

describe("service tags", () => {
  it.each(cases)("normalises $input like the server", ({ input, want }) => {
    expect(tagPaths(input)).toEqual(want);
  });

  it("offers every distinct parent and child as a filter", () => {
    expect(tagOptions(["Platform/Cache/Redis", "Local", "Platform/Database"])).toEqual([
      "Local", "Platform", "Platform/Cache", "Platform/Cache/Redis", "Platform/Database",
    ]);
  });

  it("matches every selected tag, including descendants across path boundaries", () => {
    const tags = ["Platform/Cache", "Local"];
    expect(matchesTags(tags, ["Platform", "Local"])).toBe(true);
    expect(matchesTags(tags, ["Platform/Cache"])).toBe(true);
    expect(matchesTags(tags, ["Platform", "Cloud"])).toBe(false);
    expect(matchesTags(tags, ["Plat"])).toBe(false);
    expect(matchesTags(["Platform"], ["Platform/Cache"])).toBe(false);
    expect(matchesTags([], [])).toBe(true);
  });

  it("groups multiple tags, pins among siblings, counts distinct services, and keeps Untagged last", () => {
    const rows = groupedTagRows([
      { name: "redis", tags: ["Platform", "Platform/Cache", "Local"] },
      { name: "worker", tags: ["Platform/Workers"] },
      { name: "proxy", tags: [] },
    ], new Set(["Platform", "Platform/Workers"]), new Set(["Local"]));

    expect(rows.filter((row) => !row.hidden).map((row) => row.kind === "group"
      ? [row.path, row.depth, row.count]
      : [row.path, row.depth, row.item.name])).toEqual([
      ["Platform", 0, 2],
      ["Platform", 1, "redis"],
      ["Platform/Workers", 1, 1],
      ["Platform/Workers", 2, "worker"],
      ["Platform/Cache", 1, 1],
      ["Platform/Cache", 2, "redis"],
      ["Local", 0, 1],
      [null, 0, 1],
      [null, 1, "proxy"],
    ]);
  });

  it("hides the descendants of a collapsed parent and lets Untagged collapse independently", () => {
    const rows = groupedTagRows([
      { name: "redis", tags: ["Platform/Cache/Redis"] },
      { name: "proxy", tags: [] },
    ], new Set(["Platform/Cache"]), new Set(["Platform", null]));

    expect(rows.filter((row) => !row.hidden)).toEqual([
      { kind: "group", path: "Platform", depth: 0, count: 1, hidden: false },
      { kind: "group", path: null, depth: 0, count: 1, hidden: false },
    ]);
    expect(rows.filter((row) => row.hidden).map((row) => row.path)).toEqual([
      "Platform/Cache", "Platform/Cache/Redis", "Platform/Cache/Redis", null,
    ]);
  });
});
