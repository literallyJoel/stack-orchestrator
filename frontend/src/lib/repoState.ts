import type { RepoStatus } from "@/lib/api";

export type RepoTone = "ok" | "info" | "warn" | "danger";

type State = { label: string; tone: RepoTone };

function repoProblem(r: RepoStatus): State | undefined {
  if (r.error) return { label: "Unreadable", tone: "danger" };
  if (r.conflicted > 0) return { label: r.conflicted === 1 ? "1 conflict" : `${r.conflicted} conflicts`, tone: "danger" };
  if (r.branch === "") return { label: "Detached", tone: "warn" };
  if (r.ahead > 0 && r.behind > 0) return { label: "Diverged", tone: "danger" };
  if (r.upstreamGone) return { label: "Upstream gone", tone: "warn" };
}

export function canFastForward(repo: RepoStatus) {
  return repo.behind > 0 && !repoProblem(repo);
}

export function repoState(r: RepoStatus): State {
  const problem = repoProblem(r);
  if (problem) return problem;
  if (r.changed > 0 && r.behind > 0) return { label: `${r.changed} changed · ${r.behind} behind`, tone: "warn" };
  if (r.changed > 0) return { label: `${r.changed} changed`, tone: "warn" };
  if (r.behind > 0) return { label: `${r.behind} behind`, tone: "info" };
  if (r.ahead > 0) return { label: `${r.ahead} ahead`, tone: "info" };
  if (!r.hasRemote) return { label: "No remote", tone: "ok" };
  if (!r.upstream) return { label: "No upstream", tone: "ok" };
  return { label: "Up to date", tone: "ok" };
}

export function attentionRank(r: RepoStatus): number {
  if (repoProblem(r)) return 0;
  if (r.changed > 0) return 1;
  if (r.behind > 0) return 2;
  if (r.ahead > 0) return 3;
  return 4;
}

export const repoFilterMatches = {
  all: (_repo: RepoStatus) => true,
  behind: (repo: RepoStatus) => repo.behind > 0,
  changes: (repo: RepoStatus) => repo.changed > 0,
  problems: (repo: RepoStatus) => Boolean(repoProblem(repo)),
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
