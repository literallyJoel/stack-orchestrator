import { can, InlineStatus, openDialog, useWatchJob } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { HandoffForm } from "./HandoffForm.jsx";
import { useHandoffJob, useOverview } from "./hooks.js";
import "./style.css";

function handoffKind(repo) {
  if (repo.conflicted > 0 || (repo.ahead > 0 && repo.behind > 0)) return "merge";
  if (repo.changed > 0) return "commit";
  return null;
}

const VERB = { commit: "Commit", merge: "Merge" };

function handoffLabel(kind, providerName) {
  return `${VERB[kind]} with ${providerName}`;
}

function handoffPrompt(repo, kind) {
  const context = [`Repository: ${repo.name}`, `Path: ${repo.path}`, `Branch: ${repo.branch}`];
  if (kind === "commit") {
    return [
      ...context,
      `Uncommitted changes: ${repo.changed}`,
      "",
      "Task: Organise the uncommitted changes into reasonable commits, each with a clear message in the style of this repo's history, and commit them. Don't add your own attribution to the commits, such as Co-Authored-By or generated-by lines.",
      "",
    ].join("\n");
  }
  const state = [`Ahead ${repo.ahead}, behind ${repo.behind}`];
  if (repo.conflicted > 0) state.push(`${repo.conflicted} conflicted file(s)`);
  return [
    ...context,
    state.join(", "),
    "",
    "Task: Merge the upstream branch into this branch. Resolve any conflicts sensibly, keeping both sides' intent where they agree, and run the project's tests if it has them. Commit the merge with a clear message, and don't rebase or force anything. Don't add your own attribution to the commit, such as Co-Authored-By or generated-by lines.",
    "",
  ].join("\n");
}

/**
 * The repo.actions placement: commits or merges a repo's work with the default
 * provider in one click, or opens the handoff form. It shows only when the
 * repo has work to hand off and a provider is ready.
 */
export default function HandoffButton({ repo }) {
  const kind = handoffKind(repo);
  return kind && can("handoff.Start") ? <Launch repo={repo} kind={kind} /> : null;
}

function Launch({ repo, kind }) {
  const { data: overview } = useOverview();
  const launch = useHandoffJob();
  const watchJob = useWatchJob();
  if (!overview?.providers.some((p) => p.ready)) return null;

  const providerName = overview.providers.find((p) => p.id === overview.default)?.name ?? "an agent";
  const label = handoffLabel(kind, providerName);
  const started = (info, name) => watchJob(info.id, { title: handoffLabel(kind, name), description: repo.name });

  const openForm = (failure) =>
    openDialog(
      (close) => (
        <div className="flex flex-col gap-4">
          {failure && <p className="text-sm text-muted-foreground">It did not start as saved: {failure}</p>}
          <HandoffForm
            repo={repo}
            initialPrompt={handoffPrompt(repo, kind)}
            label={(name) => handoffLabel(kind, name)}
            overview={overview}
            onStarted={(info, name) => {
              close();
              launch.follow(info.id);
              started(info, name);
            }}
          />
        </div>
      ),
      { title: label, description: `${repo.name} on ${repo.branch}.` },
    );

  const quickStart = async () => {
    let info;
    try {
      info = await launch.start({ title: label, prompt: handoffPrompt(repo, kind), repoPath: repo.path });
    } catch (e) {
      void openForm(e.message);
      return;
    }
    if (info) started(info, providerName);
  };

  return (
    <div className="flex flex-col items-end gap-1">
      <div className="inline-flex">
        <Button size="sm" variant="outline" className="rounded-r-none" onClick={() => void quickStart()} disabled={launch.running}>
          {launch.starting ? "Starting…" : launch.running ? "Running…" : label}
        </Button>
        <Button
          size="sm"
          variant="outline"
          className="rounded-l-none border-l-0 px-2"
          aria-label="More handoff options"
          disabled={launch.running}
          onClick={() => void openForm()}
        >
          <svg aria-hidden="true" viewBox="0 0 24 24" className="size-3.5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
            <path d="m6 9 6 6 6-6" />
          </svg>
        </Button>
      </div>
      {launch.running && <InlineStatus text={`${label} running. Its log is in the Jobs tab.`} busy />}
      {!launch.running && launch.error && <p className="text-xs text-destructive">{launch.error}</p>}
    </div>
  );
}
