import { describe, expect, it } from "vitest";
import type { RepoStatus } from "@/lib/api";
import { attentionRank, fetchedState, repoFilterMatches, repoState } from "./repoState";

const repo = (over: Partial<RepoStatus>): RepoStatus => ({
  name: "api",
  path: "/w/api",
  branch: "main",
  upstream: "origin/main",
  upstreamGone: false,
  ahead: 0,
  behind: 0,
  changed: 0,
  conflicted: 0,
  worktrees: [],
  fetchedAt: 1000,
  hasRemote: true,
  ...over,
});

describe("repoState", () => {
  it("names the one state a repo is in", () => {
    expect(repoState(repo({})).label).toBe("Up to date");
    expect(repoState(repo({ upstream: "" })).label).toBe("No upstream");
    expect(repoState(repo({ branch: "", conflicted: 2, changed: 2 })).label).toBe("2 conflicts");
    expect(repoState(repo({ behind: 3 })).label).toBe("3 behind");
    expect(repoState(repo({ changed: 2, behind: 1 })).label).toBe("2 changed · 1 behind");
    expect(repoState(repo({ ahead: 1, behind: 1 })).label).toBe("Diverged");
    expect(repoState(repo({ error: "boom" })).tone).toBe("danger");
    expect(repoState(repo({ branch: "" })).label).toBe("Detached");
  });
});

describe("attentionRank", () => {
  it("puts problems first and clean repos last", () => {
    const clean = repo({});
    const behind = repo({ behind: 1 });
    const changes = repo({ changed: 1 });
    expect(attentionRank(changes)).toBeLessThan(attentionRank(behind));
    expect(attentionRank(behind)).toBeLessThan(attentionRank(clean));
  });
});

describe("repoFilterMatches", () => {
  it("filters to behind, changes and problems", () => {
    const behind = repo({ behind: 1 });
    expect(repoFilterMatches.behind(behind)).toBe(true);
    expect(repoFilterMatches.behind(repo({}))).toBe(false);
    expect(repoFilterMatches.changes(repo({ changed: 1 }))).toBe(true);
    expect(repoFilterMatches.problems(repo({ error: "x" }))).toBe(true);
    expect(repoFilterMatches.problems(behind)).toBe(false);
  });
});

describe("fetchedState", () => {
  it("flags repos never fetched, and fetches older than a day", () => {
    const now = 1_000_000;
    expect(fetchedState(0, now).never).toBe(true);
    expect(fetchedState(now - 3600, now).stale).toBe(false);
    expect(fetchedState(now - 2 * 86400, now).stale).toBe(true);
  });
});

describe("repos without a remote", () => {
  it("are labelled neutrally and are not counted as problems", () => {
    const noRemote = repo({ hasRemote: false });
    expect(repoState(noRemote).label).toBe("No remote");
    expect(repoState(noRemote).tone).toBe("ok");
    expect(repoFilterMatches.problems(noRemote)).toBe(false);
    expect(attentionRank(noRemote)).toBe(attentionRank(repo({})));
  });
});
