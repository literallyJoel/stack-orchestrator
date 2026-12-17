import { useState } from "react";
import { can } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { rollOut } from "./actions.jsx";
import "./style.css";

export default function DeployAction({ stack }) {
  const [busy, setBusy] = useState(false);
  if (!can("deploy.Rollout")) return null;
  const start = async () => {
    setBusy(true);
    try {
      await rollOut(stack.id);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Button size="sm" variant="outline" disabled={busy} onClick={() => void start()}>
      {busy ? "Deploying…" : "Deploy"}
    </Button>
  );
}
