import { can, openDialog } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";
import "./style.css";

function Summary({ overlay }) {
  const { data, error } = useCall("git.SummariseOverlay", overlay);
  if (!data) return <p className={error ? "text-sm text-destructive" : "text-sm text-muted-foreground"}>{error ?? "An agent is reading the changes…"}</p>;
  return <p className="text-sm whitespace-pre-wrap">{data}</p>;
}

/** The overlay.actions placement of the agentAssist feature: an agent says in plain words what the overlay's branches change. */
export default function OverlaySummary({ overlay }) {
  if (!can("git.SummariseOverlay")) return null;
  const open = () =>
    openDialog(() => <Summary overlay={overlay.id} />, {
      title: `What ${overlay.id} changes`,
      description: "Written by an agent that read the commits and files. It changes nothing.",
    });
  return (
    <Button size="sm" variant="outline" onClick={() => void open()}>
      Summarise
    </Button>
  );
}
