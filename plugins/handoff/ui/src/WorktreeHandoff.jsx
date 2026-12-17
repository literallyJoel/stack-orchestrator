import { can, openDialog, useWatchJob } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { HandoffForm } from "./HandoffForm.jsx";
import { useOverview } from "./hooks.js";
import "./style.css";

function worktreePrompt(worktree) {
  return [`Repository: ${worktree.repo}`, `Worktree: ${worktree.path}`, `Branch: ${worktree.branch || "detached HEAD"}`, "", "Task: "].join("\n");
}

/**
 * The worktree.actions placement: opens the handoff form for work in the
 * worktree, once a provider is ready.
 */
export default function WorktreeHandoff(props) {
  return can("handoff.Start") ? <Launch {...props} /> : null;
}

function Launch({ worktree }) {
  const { data: overview } = useOverview();
  const watchJob = useWatchJob();
  if (!overview?.providers.some((p) => p.ready)) return null;

  const open = () =>
    openDialog(
      (close) => (
        <HandoffForm
          repo={{ name: worktree.repo, path: worktree.path }}
          initialPrompt={worktreePrompt(worktree)}
          label={(name) => `Hand off to ${name}`}
          overview={overview}
          onStarted={(info, name) => {
            close();
            watchJob(info.id, { title: `Hand off to ${name}`, description: worktree.path });
          }}
        />
      ),
      { title: "Hand off", description: worktree.path },
    );

  return (
    <Button size="sm" variant="outline" onClick={() => void open()}>
      Hand off
    </Button>
  );
}
