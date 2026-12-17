import { can, call, toast } from "@stack-orchestrator/ui-sdk";
import { MessageSquare } from "lucide-react";
import { Button } from "/sdk/bandstand/button.js";
import "./style.css";

// Drawn only for an overlay an agent linked a thread to (the t3.link_thread tool).
export default function OpenThread({ overlay }) {
  const thread = overlay.annotations["t3.thread"];
  if (!thread || !can("t3.OpenThread")) return null;
  return (
    <Button
      size="sm"
      variant="outline"
      title="Open the T3 Code thread working on this overlay"
      onClick={() => call("t3.OpenThread", thread).catch((e) => toast(e.message, { tone: "error" }))}
    >
      <MessageSquare aria-hidden="true" />
      Open thread
    </Button>
  );
}
