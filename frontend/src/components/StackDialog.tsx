import { useState } from "react";
import type { Stack } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { StackForm } from "./StackForm";

type Props = {
  initial?: Stack;
  trigger: string;
  onSaved: () => void;
};

export function StackDialog({ initial, trigger, onSaved }: Props) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button variant="outline" size="sm" />}>{trigger}</DialogTrigger>
      <DialogContent className="max-h-[calc(100dvh-2rem)] scroll-pb-20 overflow-y-auto pb-0 sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{initial ? "Edit stack" : "Add stack"}</DialogTitle>
        </DialogHeader>
        {open && (
          <StackForm
            initial={initial}
            onClose={() => setOpen(false)}
            onSaved={onSaved}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
