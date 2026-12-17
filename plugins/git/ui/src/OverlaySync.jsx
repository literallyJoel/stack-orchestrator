import { useState } from "react";
import { call, can, ConfirmButton, openDialog, Select, toast, useFeature, useWatchJob } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Checkbox } from "/sdk/bandstand/checkbox.js";
import { plural } from "@stack-orchestrator/plugin-ui/format.js";
import { useJobsKey, useQuery } from "@stack-orchestrator/plugin-ui/useCall.js";
import "./style.css";

/** What bringing the base into a repo's branch would do. */
function RepoLine({ repo, branch, base, behind, clean, conflicts, error }) {
  const baseName = base?.replace(/^refs\/remotes\//, "");
  const problem = error || (!clean && `Would conflict in ${conflicts.join(", ")}`);
  return (
    <li className="flex flex-wrap items-baseline gap-x-2 text-sm">
      <span className="font-medium">{repo}</span>
      <span className="font-mono text-xs">{branch}</span>
      {problem ? (
        <span className="text-destructive">{problem}</span>
      ) : (
        <span className="text-muted-foreground">{behind === 0 ? `Includes ${baseName}` : `${plural(behind, "commit")} behind ${baseName}`}</span>
      )}
    </li>
  );
}

/** With agentAssist: an agent brings the base into the branches that would conflict and resolves them, then the preview is read again. */
function ResolveWithAgent({ overlay, strategy }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const resolve = async () => {
    setBusy(true);
    setError("");
    try {
      toast(`An agent resolved the conflicts in ${(await call("git.ResolveConflicts", overlay)).join(", ")}`, { tone: "success" });
    } catch (e) {
      setError(e.message);
    }
    setBusy(false);
  };
  return (
    <div className="flex flex-col items-start gap-1">
      <ConfirmButton
        label={busy ? "An agent is resolving…" : "Resolve with an agent"}
        title="Let an agent resolve the conflicts?"
        description={`An agent will ${strategy === "merge" ? "merge the base into each conflicting branch" : "rebase each conflicting branch, rewriting its commits"} in the overlay's worktrees. It does not push. Review the result afterwards.`}
        confirmLabel="Resolve"
        disabled={busy}
        onConfirm={() => void resolve()}
      />
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}

function UpdateActions({ overlay, preview }) {
  const watchJob = useWatchJob();
  const assist = useFeature("agentAssist") && can("git.ResolveConflicts");
  const [chosen, setChosen] = useState("");
  const [error, setError] = useState("");
  const strategy = chosen || preview.strategy;
  const blocked = preview.repos.some((r) => r.error || !r.clean);
  const start = async () => {
    setError("");
    try {
      const job = await call("git.SyncOverlay", overlay, strategy);
      watchJob(job.id, { title: `Update ${overlay}`, description: `Brought the base into the branches by ${strategy}` });
    } catch (e) {
      setError(e.message);
    }
  };
  return (
    <>
      {!blocked && (
        <label className="flex flex-col gap-1.5 text-sm font-medium">
          Bring the base in by
          <Select value={strategy} onChange={setChosen}>
            <option value="rebase">Rebasing</option>
            <option value="merge">Merging</option>
          </Select>
        </label>
      )}
      <p className="text-xs text-muted-foreground">
        {!blocked && strategy === "rebase" && "Rebasing rewrites local commits. "}
        A predicted conflict blocks the update. If Git stops mid-update, earlier repos stay updated.
      </p>
      {assist && preview.repos.some((r) => !r.clean && !r.error) && <ResolveWithAgent overlay={overlay} strategy={preview.strategy} />}
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <div className="flex justify-end">
        <ConfirmButton
          label="Update branches"
          title={`Update ${overlay} by ${strategy === "rebase" ? "rebasing" : "merging"}?`}
          description={strategy === "rebase" ? "Rebasing rewrites the commits of the overlay's branches in its worktrees." : "Merging adds a merge commit to each branch that is behind."}
          confirmLabel="Update"
          disabled={blocked}
          onConfirm={() => void start()}
        />
      </div>
    </>
  );
}

function PushActions({ overlay, repos, ahead, refresh, loading }) {
  const [force, setForce] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const mismatch = ahead.find((r) => !r.branch || !repos.some((saved) => r.repo === saved.repo && r.branch === saved.branch));
  const targets = ahead.map(({ repo, branch, tip }) => ({ repo, branch, tip }));
  const summary = targets.map((r) => `${r.repo} · ${r.branch} @ ${r.tip.slice(0, 8)}`).join(", ");
  const push = async () => {
    setBusy(true);
    setError("");
    try {
      const pushed = await call("git.PushReviewed", overlay, targets, force);
      toast(`Pushed ${pushed.join(", ")}`, { tone: "success" });
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy(false);
      setForce(false);
      refresh();
    }
  };
  return (
    <>
      <ul className="flex flex-col gap-1 text-sm">
        {ahead.map((r) => (
          <li key={r.repo} className="flex flex-wrap items-baseline gap-x-2">
            <span className="font-medium">{r.repo}</span>
            <span className="font-mono text-xs">{r.branch || "detached HEAD"}</span>
            <span className="text-muted-foreground">{plural(r.ahead, "commit")} to push · {r.tip.slice(0, 8)}</span>
          </li>
        ))}
      </ul>
      {mismatch && <p className="text-sm text-destructive">Switch {mismatch.repo} back to its saved branch before pushing.</p>}
      {!mismatch && (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox checked={force} onCheckedChange={setForce} disabled={busy} />
          <span>
            Replace what origin has
            <span className="block text-xs text-muted-foreground">Use only after rebasing published commits. Git checks for other pushes first.</span>
          </span>
        </label>
      )}
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <div className="flex justify-end">
        <ConfirmButton
          label={busy ? "Pushing…" : "Push"}
          title={`Push ${plural(ahead.length, "branch", "branches")} of ${overlay}?`}
          description={`${summary}.${force ? " This can replace published history." : ""}`}
          confirmVariant={force ? "destructive" : "default"}
          confirmLabel="Push"
          disabled={busy || loading || !!mismatch}
          onConfirm={() => void push()}
        />
      </div>
    </>
  );
}

function KeepUpToDate({ overlay }) {
  const jobs = useJobsKey();
  const preview = useQuery("git.SyncPreview", [overlay], jobs);
  const unpushed = useQuery("git.Unpushed", [overlay], jobs);
  const failure = preview.error || unpushed.error;
  const refresh = () => {
    preview.reload();
    unpushed.reload();
  };
  if (failure) {
    return (
      <div className="flex flex-col items-start gap-2">
        <p role="alert" className="text-sm text-destructive">{failure}</p>
        <Button size="sm" variant="outline" onClick={refresh}>Try again</Button>
      </div>
    );
  }
  if (!preview.data || !unpushed.data) return <p className="text-sm text-muted-foreground">Checking the repos…</p>;
  const ahead = unpushed.data.filter((r) => r.ahead > 0);
  return (
    <div className="flex flex-col gap-4 [overflow-wrap:anywhere]">
      <section aria-label="Update" className="flex flex-col gap-2">
        <ul className="flex flex-col gap-1">
          {preview.data.repos.map((r) => (
            <RepoLine key={r.repo} {...r} />
          ))}
        </ul>
        {preview.data.repos.some((r) => r.behind || !r.clean || r.error) && <UpdateActions overlay={overlay} preview={preview.data} />}
      </section>
      {can("git.PushReviewed") && (
        <section aria-label="Push" className="flex flex-col gap-2 border-t pt-3">
          {ahead.length > 0 ? (
            <PushActions overlay={overlay} repos={preview.data.repos} ahead={ahead} refresh={refresh} loading={preview.loading || unpushed.loading} />
          ) : (
            <p className="text-sm text-muted-foreground">
              {unpushed.data.length ? "No local commits to push." : "Activate this overlay to create its worktrees before pushing."}
            </p>
          )}
        </section>
      )}
    </div>
  );
}

/** The overlay.actions placement: brings the base into the overlay's branches across repos, then pushes them as a separate step. */
export default function OverlaySync({ overlay }) {
  if (!can("git.SyncOverlay")) return null;
  const open = () =>
    openDialog(() => <KeepUpToDate overlay={overlay.id} />, {
      title: `Keep ${overlay.id} up to date`,
      description: "Check each branch against its default branch, then review what to push.",
    });
  return (
    <Button size="sm" variant="outline" onClick={() => void open()}>
      Keep up to date
    </Button>
  );
}
