import { useState, type ReactElement, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";

type Props = {
  label: string;
  title: string;
  description: string;
  confirmLabel: string;
  confirmVariant?: "default" | "destructive";
  size?: "default" | "sm";
  disabled?: boolean;
  icon?: ReactNode;
  wrapTrigger?: (trigger: ReactElement) => ReactNode;
  onConfirm: () => void;
};

export function ConfirmButton({
  label,
  title,
  description,
  confirmLabel,
  confirmVariant = "default",
  size = "sm",
  disabled,
  icon,
  wrapTrigger,
  onConfirm,
}: Props) {
  const [open, setOpen] = useState(false);
  const trigger = (
    <DialogTrigger
      render={
        icon ? (
          <Button variant="ghost" size="icon-sm" aria-label={label} title={label} disabled={disabled} />
        ) : (
          <Button variant="outline" size={size} disabled={disabled} />
        )
      }
    >
      {icon ?? label}
    </DialogTrigger>
  );
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      {wrapTrigger ? wrapTrigger(trigger) : trigger}
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button
            variant={confirmVariant}
            onClick={() => {
              setOpen(false);
              onConfirm();
            }}
          >
            {confirmLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
