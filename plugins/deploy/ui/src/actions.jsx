import { useState } from "react";
import { call, openDialog, PluginSlot, toast } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Input } from "/sdk/bandstand/input.js";
import "./style.css";

// A rollout or rollback returns once it has finished, and fails with why it
// did not. Its progress is on the Deployments page and in the Jobs tab.
async function finish(started, done) {
  try {
    await started;
    toast(done, { tone: "success" });
  } catch (e) {
    toast(e.message, { tone: "error" });
  }
}

function RefForm({ stackId, close }) {
  const [ref, setRef] = useState("");
  return (
    <form
      className="flex flex-col gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        close(ref.trim());
      }}
    >
      <Input autoFocus aria-label="Git ref" placeholder="main, a tag or a commit" value={ref} onChange={(e) => setRef(e.target.value)} />
      {ref.trim() && <PluginSlot name="deploy.rolloutPreview" props={{ stack: stackId, gitRef: ref.trim() }} />}
      <div className="flex justify-end">
        <Button type="submit" disabled={!ref.trim()}>
          Deploy
        </Button>
      </div>
    </form>
  );
}

/** Asks for a git ref, then rolls the stack out to it. Resolves once it has finished. */
export async function rollOut(stackId) {
  const ref = await openDialog((close) => <RefForm stackId={stackId} close={close} />, {
    title: `Deploy ${stackId}`,
    description: "Fetches the stack's repos, checks out the ref, builds and replaces the running services.",
  });
  if (ref) await finish(call("deploy.Rollout", stackId, ref), `Deployed ${stackId} at ${ref}`);
}

/** Asks to confirm, then starts the stack with the images it ran before. Resolves once it has finished. */
export async function rollBack(stackId) {
  const confirmed = await openDialog(
    (close) => (
      <div className="flex justify-end gap-2">
        <Button variant="outline" onClick={() => close(false)}>
          Cancel
        </Button>
        <Button variant="destructive" onClick={() => close(true)}>
          Roll back
        </Button>
      </div>
    ),
    {
      title: `Roll back ${stackId}`,
      description: "Starts the previous images and keeps the current Git checkout. A Blue-green swap can run migrations from those images. Rolling back images does not undo database changes.",
    },
  );
  if (confirmed) await finish(call("deploy.Rollback", stackId), `Rolled ${stackId} back`);
}
