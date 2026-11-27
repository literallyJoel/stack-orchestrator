import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { timeAgo } from "./format";

describe("timeAgo", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-11-20T12:00:00Z"));
  });
  afterEach(() => vi.useRealTimers());

  it("describes recent and older times", () => {
    const now = Date.parse("2026-11-20T12:00:00Z") / 1000;
    expect(timeAgo(now - 30)).toBe("just now");
    expect(timeAgo(now - 3 * 3600)).toBe("3 hours ago");
    expect(timeAgo(now - 3 * 86400)).toBe("3 days ago");
  });
});
