import { can, openDialog, toast, useWatchJob } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { plural } from "@stack-orchestrator/plugin-ui/format.js";
import { BranchSetForm, repoNames } from "./BranchSetForm.jsx";
import { useOverview } from "./hooks.js";
import "./style.css";

/** The repos.actions placement, also on the board: New branch set…, in a dialog. */
export default function BranchSetAction() {
  const { data } = useOverview();
  const watchJob = useWatchJob();
  if (!can("git.CreateBranchSet")) return null;
  const open = async () => {
    const done = await openDialog((close) => <BranchSetForm repos={repoNames(data)} offerStart onDone={close} />, {
      title: "New branch set",
      description: "Creates the same branch in each repo you pick, in all of them or none.",
    });
    if (!done) return;
    toast(`Created ${done.set.branch} in ${plural(done.set.repos.length, "repo")}`, { tone: "success" });
    const { overlay, job } = done.started;
    if (job) watchJob(job.id, { title: `Overlay ${overlay}`, description: "The stack now runs from it" });
  };
  return (
    <Button size="sm" variant="outline" disabled={!data} onClick={() => void open()}>
      New branch set…
    </Button>
  );
}
