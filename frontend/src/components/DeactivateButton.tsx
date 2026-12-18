import { can } from "@/lib/host";
import { useActions } from "@/lib/actions";
import { api } from "@/lib/api";
import { ConfirmButton } from "./ConfirmButton";

export function DeactivateButton() {
  const { startJob } = useActions();
  if (!can("OverlayService.Deactivate")) return null;
  return (
    <ConfirmButton
      label="Use main checkouts"
      title="Run from the main checkouts?"
      description="The services the overlay used are recreated from your main checkouts. Its worktrees are kept."
      confirmLabel="Use main checkouts"
      onConfirm={() => startJob(api.deactivateOverlay())}
    />
  );
}
