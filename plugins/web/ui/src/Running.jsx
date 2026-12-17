import { useRunning } from "@stack-orchestrator/ui-sdk";
import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { useDeployed } from "./hooks.js";
import { Empty, Loaded, mono } from "./parts.jsx";

/** Whether the checked-out commit is the deployed one: a short hash and a longer one match when one starts the other. */
export function sameCommit(checkedOut, deployed) {
  if (!checkedOut || !deployed) return false;
  return deployed.startsWith(checkedOut) || checkedOut.startsWith(deployed);
}

const short = (hash) => hash.slice(0, 7);

function RunBadge({ run }) {
  if (run.kind === "overlay") return <StatusBadge tone="pink">Overlay: {run.overlay}</StatusBadge>;
  if (run.kind === "temporary") return <StatusBadge tone="sun">Temporary overlay: {run.overlay}</StatusBadge>;
  return <StatusBadge tone="neutral">Main</StatusBadge>;
}

function Deployed({ repo, deployed }) {
  // No deploy plugin here, or it has deployed nothing yet: nothing to compare.
  if (!deployed) return null;
  const commit = deployed.commits[repo.repo];
  if (!commit) return null;
  return sameCommit(repo.commit, commit) ? (
    <StatusBadge className="ml-auto" tone="positive">Deployed</StatusBadge>
  ) : (
    <span className="ml-auto flex flex-wrap items-center gap-1.5">
      <StatusBadge tone="warning">Differs from deployed</StatusBadge>
      <span className="text-muted-foreground">deployed <span className={mono}>{short(commit)}</span></span>
    </span>
  );
}

function Repo({ repo, deployed, service }) {
  return (
    <li className="grid grid-cols-1 gap-0.5 border-t border-border pt-2 first:border-t-0 first:pt-0" data-repo={repo.repo}>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        {repo.repo !== service && <span className="font-medium">{repo.repo}</span>}
        <span className={`${mono} text-muted-foreground`}>{repo.branch || "detached"}</span>
        {repo.overlay && <StatusBadge tone="pink">{repo.overlay}</StatusBadge>}
        {repo.ahead > 0 && <span className="tabular-nums text-muted-foreground" title="Commits ahead of upstream">↑{repo.ahead}<span className="sr-only"> ahead</span></span>}
        {repo.behind > 0 && <span className="tabular-nums text-muted-foreground" title="Commits behind upstream">↓{repo.behind}<span className="sr-only"> behind</span></span>}
        {repo.changed > 0 && <StatusBadge tone="warning">{repo.changed} uncommitted</StatusBadge>}
        <Deployed repo={repo} deployed={deployed} />
      </div>
      {repo.error ? (
        <span className="text-destructive">{repo.error}</span>
      ) : (
        <div className="flex min-w-0 items-baseline gap-2">
          <span className={mono}>{repo.commit}</span>
          <span className="min-w-0 flex-1 truncate text-muted-foreground" title={repo.subject}>{repo.subject}</span>
        </div>
      )}
    </li>
  );
}

/** What the stack's services run from: the run, and each service's repos with branch and commit, and what the deploy plugin has deployed. */
export function RunningCard({ stackId }) {
  const running = useRunning(stackId);
  const deployed = useDeployed(running?.stackId);
  return (
    <Loaded title="What's running" value={running} action={running && <RunBadge run={running.run} />}>
      {running && (
        <>
          {running.run.kind === "temporary" && (
            <span className="text-muted-foreground">
              goes back to {running.run.returnTo ? `overlay ${running.run.returnTo}` : "main"}
            </span>
          )}
          {deployed === null && <span className="text-muted-foreground">Nothing has been deployed yet.</span>}
          {running.services.length === 0 ? (
            <Empty>No service details yet.</Empty>
          ) : (
            <ul className="dashboard-list m-0 grid grid-cols-1 list-none gap-2 p-0">
              {running.services.map((service) => (
                <li key={service.service} className="grid grid-cols-1 gap-1.5 border-t border-border pt-2 first:border-t-0 first:pt-0" data-service={service.service}>
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <span className="flex items-center gap-1.5 font-semibold">{service.service}</span>
                    <span className={`${mono} min-w-0 truncate text-muted-foreground`} title={service.image}>{service.image}</span>
                    {service.repos.length === 0 && <span className="ml-auto text-muted-foreground">Image only</span>}
                  </div>
                  {service.repos.length > 0 && (
                    <ul className="m-0 grid grid-cols-1 list-none gap-2 border-l-2 border-border pl-2">
                      {service.repos.map((repo) => <Repo key={`${repo.repo}:${repo.overlay}`} repo={repo} deployed={deployed} service={service.service} />)}
                    </ul>
                  )}
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </Loaded>
  );
}
