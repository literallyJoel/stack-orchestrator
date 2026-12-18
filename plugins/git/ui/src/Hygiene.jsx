import { useState } from "react";
import { can, ConfirmButton } from "@stack-orchestrator/ui-sdk";
import { Card, CardContent, CardHeader, CardTitle } from "/sdk/bandstand/card.js";
import { Checkbox } from "/sdk/bandstand/checkbox.js";
import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { ago, plural } from "@stack-orchestrator/plugin-ui/format.js";
import { useJobsKey, useQuery } from "@stack-orchestrator/plugin-ui/useCall.js";
import { useStartJob } from "./hooks.js";
import "./style.css";

const branchKey = (b) => `${b.repo}\0${b.branch}\0${b.tip}\0${b.unpushed}`;
const stashKey = (s) => `${s.repo}\0${s.hash}`;
const reasons = (b) => [b.merged && "Merged", b.upstreamGone && "Upstream gone"].filter(Boolean).join(", ");

/** Picks among items by key; what has gone since is ignored. */
function usePicked(items, keyOf) {
  const [keys, setKeys] = useState([]);
  const picked = items.filter((item) => keys.includes(keyOf(item)));
  const toggle = (item) => setKeys((now) => (now.includes(keyOf(item)) ? now.filter((k) => k !== keyOf(item)) : [...now, keyOf(item)]));
  return { picked, toggle, has: (item) => keys.includes(keyOf(item)) };
}

function Section({ title, empty, children, action, error }) {
  return (
    <section aria-label={title} className="flex flex-col gap-2 wrap-anywhere">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-medium">{title}</h3>
        {action}
      </div>
      {children || <p className="text-sm text-muted-foreground">{empty}</p>}
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
    </section>
  );
}

function Branches({ branches }) {
  const { picked, toggle, has } = usePicked(branches, branchKey);
  const job = useStartJob("git.DeleteBranches", { title: "Delete branches", description: "Deleted the local branches" });
  const details = picked.map((b) => `${b.branch} in ${b.repo}${b.unpushed ? " (unpushed commits)" : ""}`).join(", ");
  const warning = picked.some((b) => b.unpushed) ? " Unpushed commits may be lost." : "";
  return (
    <Section
      title="Branches"
      empty="No merged branches or branches whose upstream is gone."
      error={job.error}
      action={
        can("git.DeleteBranches") && (
          <ConfirmButton
            label={job.busy ? "Deleting…" : "Delete selected"}
            title={`Delete ${plural(picked.length, "branch", "branches")}?`}
            description={`This deletes ${details} locally.${warning} Nothing on origin changes.`}
            confirmLabel="Delete"
            confirmVariant="destructive"
            disabled={job.busy || picked.length === 0}
            onConfirm={() => void job.start(picked.map((b) => ({ repo: b.repo, branch: b.branch, expectedTip: b.tip, discardUnpushed: b.unpushed })))}
          />
        )
      }
    >
      {branches.length > 0 && (
        <ul className="flex flex-col gap-1.5">
          {branches.map((b) => (
            <li key={branchKey(b)}>
              <label className="flex flex-wrap items-center gap-2 text-sm">
                <Checkbox
                  checked={has(b)}
                  onCheckedChange={() => toggle(b)}
                  aria-label={b.unpushed ? `${b.repo} ${b.branch}, and its unpushed commits` : `${b.repo} ${b.branch}`}
                />
                <span className="font-medium">{b.repo}</span>
                <span className="break-all font-mono text-xs">{b.branch}</span>
                <span className="text-xs text-muted-foreground">{reasons(b)}</span>
                {b.unpushed && <StatusBadge tone="warning">Unpushed commits</StatusBadge>}
                <span className="text-xs text-muted-foreground">{ago(b.updated)}</span>
              </label>
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

function Worktrees({ worktrees }) {
  const job = useStartJob("git.PruneWorktrees", { title: "Prune worktrees", description: "Removed stale worktree records" });
  const repos = [...new Set(worktrees.map((w) => w.repo))];
  return (
    <Section
      title="Missing worktrees"
      empty="No missing worktrees to prune."
      error={job.error}
      action={
        can("git.PruneWorktrees") && (
          <ConfirmButton
            label={job.busy ? "Pruning…" : "Prune all"}
            title="Prune these worktrees?"
            description="Git forgets missing worktrees in these repos, freeing their branches. Existing and locked worktrees are kept."
            confirmLabel="Prune"
            disabled={job.busy || worktrees.length === 0}
            onConfirm={() => void job.start(repos)}
          />
        )
      }
    >
      {worktrees.length > 0 && (
        <ul className="flex flex-col gap-1 text-sm">
          {worktrees.map((w) => (
            <li key={w.path}>
              <span className="font-medium">{w.repo}</span> <span className="font-mono text-xs break-all">{w.path}</span>
              {w.overlay && <span className="text-xs text-muted-foreground"> overlay {w.overlay}</span>}
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

function Stashes({ stashes }) {
  const { picked, toggle, has } = usePicked(stashes, stashKey);
  const job = useStartJob("git.DropStashes", { title: "Drop stashes", description: "Dropped the stashes" });
  return (
    <Section
      title="Old stashes"
      empty="No stash is older than 30 days."
      error={job.error}
      action={
        can("git.DropStashes") && (
          <ConfirmButton
            label={job.busy ? "Dropping…" : "Drop selected"}
            title={`Drop ${plural(picked.length, "stash", "stashes")}?`}
            description={`Drop ${picked.map((s) => `${s.repo} ${s.hash.slice(0, 8)} (${s.message})`).join(", ")}? You can’t restore a dropped stash from the app.`}
            confirmLabel="Drop"
            confirmVariant="destructive"
            disabled={job.busy || picked.length === 0}
            onConfirm={() => void job.start(picked.map((s) => ({ repo: s.repo, hash: s.hash })))}
          />
        )
      }
    >
      {stashes.length > 0 && (
        <ul className="flex flex-col gap-1.5">
          {stashes.map((s) => (
            <li key={stashKey(s)}>
              <label className="flex flex-wrap items-center gap-2 text-sm">
                <Checkbox checked={has(s)} onCheckedChange={() => toggle(s)} aria-label={`${s.repo} stash ${s.message}, ${s.hash.slice(0, 8)}`} />
                <span className="font-medium">{s.repo}</span>
                <span className="font-mono text-xs">{s.hash.slice(0, 8)}</span>
                <span className="wrap-anywhere">{s.message}</span>
                <span className="text-xs text-muted-foreground">{ago(s.time)}</span>
              </label>
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

/**
 * Branch hygiene, part of the page: what can be cleaned up across every repo,
 * all of it local. Each action lists what it will do and asks first.
 */
export default function Hygiene() {
  const { data, error } = useQuery("git.Hygiene", [], useJobsKey());
  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle>
          <h2>Branch hygiene</h2>
        </CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {error || !data ? (
          <p className={error ? "text-destructive" : "text-muted-foreground"}>{error ?? "Looking through the repos…"}</p>
        ) : (
          <>
            <p className="text-sm text-muted-foreground">Local branches, worktrees and stashes only. A branch checked out anywhere is never offered.</p>
            {data.errors.map((message) => (
              <p key={message} className="text-sm text-destructive">
                {message}
              </p>
            ))}
            <Branches branches={data.branches} />
            <Worktrees worktrees={data.worktrees} />
            <Stashes stashes={data.stashes} />
          </>
        )}
      </CardContent>
    </Card>
  );
}
