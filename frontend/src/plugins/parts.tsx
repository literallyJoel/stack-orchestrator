import { Button } from "@/components/ui/button";
import { DialogFooter } from "@/components/ui/dialog";
import { openDialog } from "./dialogs";

// Small pieces that several plugins' UIs draw the same way. They live in the
// SDK so each bundle doesn't carry its own copy.

export { InlineStatus } from "@/components/InlineStatus";
export { Select } from "@/components/Select";

/** A button that asks before it runs onConfirm. */
export function ConfirmButton({
  label,
  title,
  description,
  confirmLabel,
  confirmVariant = "default",
  disabled,
  onConfirm,
}: {
  label: string;
  title: string;
  description?: string;
  confirmLabel: string;
  confirmVariant?: "default" | "destructive";
  disabled?: boolean;
  onConfirm: () => void;
}) {
  const ask = async () => {
    const confirmed = await openDialog(
      (close) => (
        <DialogFooter>
          <Button variant="outline" onClick={() => close()}>Cancel</Button>
          <Button variant={confirmVariant} onClick={() => close(true)}>{confirmLabel}</Button>
        </DialogFooter>
      ),
      { title, description },
    );
    if (confirmed) onConfirm();
  };
  return <Button variant="outline" size="sm" disabled={disabled} onClick={() => void ask()}>{label}</Button>;
}
