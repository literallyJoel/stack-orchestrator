import { useState } from "react";
import { Play } from "lucide-react";
import { api, type Stack } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";

/**
 * Starts the stack. When a service's swap strategy can't run, it first asks
 * whether to recreate the service instead, unless the stack does that without
 * asking.
 */
export function StartButton({ stack }: { stack: Stack }) {
  const { startJob } = useActions();
  const [unavailable, setUnavailable] = useState<string[]>([]);

  const start = async () => {
    // If the check fails, Up refuses with the reason itself.
    const reasons = stack.strategies
      ? await api.unavailableStrategies(stack.id).then((r) => Object.values(r).filter((reason) => reason !== undefined), () => [])
      : [];
    if (reasons.length > 0) setUnavailable(reasons);
    else void startJob(api.stackUp(stack.id));
  };
  const recreate = () => {
    setUnavailable([]);
    void startJob(api.stackUpWithRecreate(stack.id));
  };

  return (
    <>
      <Button onClick={() => void start()}><Play aria-hidden="true" />Start</Button>
      <Dialog open={unavailable.length > 0} onOpenChange={(open) => { if (!open) setUnavailable([]); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Use recreate?</DialogTitle>
            <DialogDescription>
              {unavailable.map((reason) => `${reason[0].toUpperCase()}${reason.slice(1)}.`).join(" ")} Recreate stops each of these services before its new containers start.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setUnavailable([])}>Cancel</Button>
            <Button onClick={recreate}>Use recreate</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
