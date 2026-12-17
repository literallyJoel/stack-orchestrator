import { can } from "@stack-orchestrator/ui-sdk";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";
import { RepoChanges } from "./OverlayChanges.jsx";
import { useDebounced } from "./hooks.js";
import "./style.css";

function Preview({ stack, gitRef }) {
  const { data, error } = useCall("git.DeployChanges", stack, useDebounced(gitRef));
  if (!error && (!data || data.length === 0)) return null;
  return (
    <section aria-label="What this will ship" className="flex flex-col gap-2">
      <h3 className="text-sm font-medium">What this will ship</h3>
      {error ? <p className="text-sm text-destructive">{error}</p> : data.map((changes) => <RepoChanges key={changes.repo} {...changes} />)}
    </section>
  );
}

/**
 * The deploy.rolloutPreview placement: what a rollout of the ref would ship
 * beyond what the stack runs now, as of each repo's last fetch.
 */
export default function DeployChanges(props) {
  return can("git.DeployChanges") ? <Preview {...props} /> : null;
}
