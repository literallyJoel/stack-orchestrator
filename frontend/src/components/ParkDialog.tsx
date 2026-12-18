import { useState } from "react";
import { api, type StackCheckout } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

/** Main checkouts that are on a branch other than their default branch. */
export function parkable(checkouts: StackCheckout[]) {
  return checkouts.filter((checkout) => !checkout.overlay && !checkout.error && checkout.branch && !checkout.onDefault);
}

/** Moves work in the main checkouts into a new overlay, freeing them for something else. */
export function ParkDialog({ checkouts }: { checkouts: StackCheckout[] }) {
  const { startJob } = useActions();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [selected, setSelected] = useState<string[]>([]);
  const reset = () => {
    setName(checkouts[0]?.branch ?? "");
    setSelected(checkouts.map((checkout) => checkout.repo));
  };
  const toggle = (repo: string, checked: boolean) =>
    setSelected((current) => (checked ? [...current, repo] : current.filter((name) => name !== repo)));
  const park = async () => {
    setOpen(false);
    await startJob(api.parkInOverlay(name.trim(), selected));
  };

  return (
    <Dialog open={open} onOpenChange={(value) => {
      setOpen(value);
      if (value) reset();
    }}>
      <DialogTrigger render={<Button size="sm" variant="outline" />}>Park in overlay</DialogTrigger>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Park work in an overlay</DialogTitle>
          <DialogDescription>
            Moves the selected branches and their uncommitted changes into a new overlay's worktrees. Each main checkout
            switches to its default branch. Run the overlay later to pick the work up where you left it.
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-1.5">
          <Label htmlFor="park-name">Overlay name</Label>
          <Input id="park-name" value={name} onChange={(event) => setName(event.target.value)} />
        </div>
        <fieldset className="grid gap-2">
          <legend className="mb-1.5 text-sm font-medium">Repos</legend>
          {checkouts.map(({ repo, branch, changed }) => (
            <label key={repo} className="flex items-start gap-2 text-sm">
              <Checkbox className="mt-0.5" checked={selected.includes(repo)} onCheckedChange={(checked) => toggle(repo, checked)} />
              <span className="min-w-0">
                <span className="font-semibold">{repo}</span>
                <span className="block font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">
                  {branch}{changed > 0 && ` · ${changed} uncommitted`}
                </span>
              </span>
            </label>
          ))}
        </fieldset>
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>Cancel</Button>
          <Button onClick={() => void park()} disabled={!name.trim() || selected.length === 0}>Park</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
