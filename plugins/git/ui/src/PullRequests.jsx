import { useState } from "react";
import { host, InlineStatus } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { ago } from "@stack-orchestrator/plugin-ui/format.js";
import { refreshPullRequests, usePullRequests } from "./hooks.js";
import "./style.css";

const ci = {
  success: { tone: "positive", label: "CI passed" },
  failure: { tone: "destructive", label: "CI failed" },
  pending: { tone: "warning", label: "CI running" },
};

/** The open pull request a repo's branch is checked out for, if any. */
export function pullRequestOf(pulls, repo, branch) {
  return pulls?.find((r) => r.repo === repo)?.pullRequests.find((pr) => pr.localBranch === branch);
}

/** A pull request's number, whether it is a draft, and its CI, named after its repo when given. */
export function PullRequestBadge({ pr, repo }) {
  const status = ci[pr.ci];
  return (
    <StatusBadge tone={status?.tone ?? "neutral"} title={pr.title}>
      {[repo, pr.draft ? `Draft #${pr.number}` : `#${pr.number}`, status?.label].filter(Boolean).join(" · ")}
    </StatusBadge>
  );
}

export function usePullRequestGroups() {
  const { data, error } = usePullRequests();
  return {
    loading: !data && !error,
    error,
    hasRepos: Boolean(data?.length),
    failed: data?.filter((r) => r.error) ?? [],
    open: data?.filter((r) => !r.error && r.pullRequests.length) ?? [],
  };
}

export function PullRequestGroups({ result: { loading, error, hasRepos, failed, open }, children }) {
  const [retrying, setRetrying] = useState(false);
  async function retry() {
    setRetrying(true);
    await refreshPullRequests();
    setRetrying(false);
  }
  function group(r) {
    return (
      <section key={r.repo} aria-label={r.repo} className="flex flex-col gap-1">
        <h3 className="text-sm font-medium">{r.repo}</h3>
        {r.error ? <p className="text-sm text-destructive">{r.error}</p> : children(r)}
      </section>
    );
  }
  if (loading) return <InlineStatus text="Loading pull requests…" busy />;
  if (!error && !failed.length && !open.length) {
    return (
      <p className="text-sm text-muted-foreground">
        {hasRepos ? "There are no open pull requests." : "No repo of the workspace is on GitHub."}
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-3 wrap-anywhere">
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {failed.map(group)}
      {(error || failed.length > 0) && (
        <Button type="button" size="sm" variant="outline" className="self-start" disabled={retrying} onClick={retry}>
          {retrying ? "Retrying…" : "Try again"}
        </Button>
      )}
      {open.map(group)}
    </div>
  );
}

export function PullRequestList() {
  const result = usePullRequestGroups();
  return (
    <PullRequestGroups result={result}>
      {(r) => (
        <ul className="flex flex-col gap-1.5">
          {r.pullRequests.map((pr) => (
            <li key={pr.number} className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
              <Button size="sm" variant="link" className="h-auto min-w-0 p-0 text-left whitespace-normal" onClick={() => void host.openURL(pr.url)}>
                {pr.title}
              </Button>
              <PullRequestBadge pr={pr} />
              <span className="text-xs text-muted-foreground">
                <span className="font-mono">{pr.fork ? `${pr.branch} (fork)` : pr.branch}</span> by {pr.author}, {ago(pr.updated)}
              </span>
            </li>
          ))}
        </ul>
      )}
    </PullRequestGroups>
  );
}
