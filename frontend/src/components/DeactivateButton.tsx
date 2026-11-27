import { useActions } from "@/lib/actions";
import { api } from "@/lib/api";
import { ConfirmButton } from "./ConfirmButton";

export function DeactivateButton() {
  const { startJob } = useActions();
  return (
    <ConfirmButton
      label="Deactivate"
      title="Deactivate the overlay?"
      description="The services it used are recreated from the base stack. Worktrees are kept."
      confirmLabel="Deactivate"
      onConfirm={() => startJob(api.deactivateOverlay())}
    />
  );
}
