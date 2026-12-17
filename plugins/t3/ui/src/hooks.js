import { useRef, useState } from "react";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";

/**
 * The connection status, and a way to change it: `change` runs a write, then
 * reads the status back, and ignores edits made before that is done, so a
 * second edit never builds on settings the first has not saved yet.
 */
export function useStatusChange() {
  const status = useCall("t3.Status");
  const writing = useRef(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState(null);

  const change = async (write) => {
    if (writing.current || status.loading) return;
    writing.current = true;
    setSaving(true);
    setError(null);
    try {
      await write();
      status.reload();
    } catch (failure) {
      setError(failure.message);
    } finally {
      writing.current = false;
      setSaving(false);
    }
  };
  return { status, change, busy: saving || status.loading, error };
}
