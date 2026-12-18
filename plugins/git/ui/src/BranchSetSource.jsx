import { InlineStatus } from "@stack-orchestrator/ui-sdk";
import { BranchSetForm, repoNames } from "./BranchSetForm.jsx";
import { useOverview } from "./hooks.js";
import "./style.css";

/**
 * The overlay.source placement: creates a branch set, then fills the New
 * overlay dialog with its repos and branches, named after the branch.
 */
export default function BranchSetSource({ onPick }) {
  const { data, error } = useOverview();
  if (!data) return error ? <p className="text-sm text-destructive">{error}</p> : <InlineStatus text="Loading repos…" busy />;
  return (
    <BranchSetForm
      repos={repoNames(data)}
      onDone={({ set }) => onPick({ name: set.branch, repos: set.repos.map((repo) => ({ repo, branch: set.branch })) })}
    />
  );
}
