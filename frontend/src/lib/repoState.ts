import type { RepoStatus } from "@/lib/api";

export type RepoTone = "ok" | "info" | "warn" | "danger";

export function isDiverged(repo: RepoStatus) {
  return repo.ahead > 0 && repo.behind > 0;
}

export function repoState(r: RepoStatus): { label: string; tone: RepoTone } {
  if (r.error) return { label: "Unreadable", tone: "danger" };
  if (r.branch === "") return { label: "Detached", tone: "warn" };
  if (isDiverged(r)) return { label: "Diverged", tone: "danger" };
  if (r.changed > 0 && r.behind > 0) return { label: `${r.changed} changed · ${r.behind} behind`, tone: "warn" };
  if (r.changed > 0) return { label: `${r.changed} changed`, tone: "warn" };
  if (!r.hasRemote) return { label: "No remote", tone: "ok" };
  if (r.behind > 0) return { label: `${r.behind} behind`, tone: "info" };
  if (r.ahead > 0) return { label: `${r.ahead} ahead`, tone: "info" };
  return { label: "Up to date", tone: "ok" };
}

export function attentionRank(r: RepoStatus): number {
  if (r.error || isDiverged(r)) return 0;
  if (r.changed > 0) return 1;
  if (r.behind > 0) return 2;
  if (r.branch === "") return 3;
  if (r.ahead > 0) return 4;
  return 5;
}

export const repoFilterMatches = {
  all: (_repo: RepoStatus) => true,
  behind: (repo: RepoStatus) => repo.behind > 0,
  changes: (repo: RepoStatus) => repo.changed > 0,
  problems: (repo: RepoStatus) => Boolean(repo.error) || isDiverged(repo) || repo.branch === "",
};

export type RepoFilter = keyof typeof repoFilterMatches;

const STALE_AFTER_SECONDS = 24 * 3600;

export function fetchedState(fetchedAt: number, nowSeconds: number): { stale: boolean; never: boolean; ago: number } {
  if (!fetchedAt) return { stale: true, never: true, ago: 0 };
  const ago = Math.max(0, nowSeconds - fetchedAt);
  return { stale: ago > STALE_AFTER_SECONDS, never: false, ago };
}

export function ageText(seconds: number): string {
  if (seconds < 60) return "just now";
  if (seconds < 3600) return `${Math.floor(seconds / 60)} min ago`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)} h ago`;
  return `${Math.floor(seconds / 86400)} d ago`;
}
