import { useEffect, useRef, useState } from "react";
import { Plus, X } from "lucide-react";
import { api, type OverlayRepo } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { useAsync } from "@/lib/useAsync";
import { useInlineJob } from "@/lib/inlineJob";
import { can } from "@/lib/host";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { BranchPicker } from "./BranchPicker";
import { OverlayDialog } from "./OverlayDialog";
import { OverlaySources } from "./OverlaySources";
import { WorktreeRemovalDialog } from "./WorktreeRemovalDialog";

type Row = { repo: string; branch: string };

/**
 * The quick way to run the stack from a branch: one repo and branch, then
 * Start. "Add another repo" covers a few, and "More options…" opens the full
 * overlay editor (steps, environment, a name) with the same choices filled in.
 * Both start the overlay the same way, as a temporary one.
 */
export function TemporaryOverlayDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { watchJob } = useActions();
  const launch = useInlineJob();
  const [rows, setRows] = useState<Row[]>([{ repo: "", branch: "" }]);
  const [editing, setEditing] = useState(false);
  const names = useAsync(() => (open ? api.repoNames() : Promise.resolve([])), open ? "open" : "closed");
  // The parent opens it, so each opening starts afresh here, not in onOpenChange.
  const wasOpen = useRef(false);
  useEffect(() => {
    if (open && !wasOpen.current) {
      launch.reset();
      setRows([{ repo: "", branch: "" }]);
    }
    wasOpen.current = open;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const repoNames = names.data ?? [];
  const picked = rows.filter((row) => row.repo !== "");
  const ready = picked.length > 0 && picked.every((row) => row.branch !== "") && !launch.running;
  const free = (current: string) => repoNames.filter((repo) => repo === current || !rows.some((row) => row.repo === repo));
  const canAdd = rows.every((row) => row.repo !== "") && rows.length < repoNames.length;

  const edit = (index: number, patch: Partial<Row>) =>
    setRows((prev) => prev.map((row, i) => (i === index ? { ...row, ...patch } : row)));

  const start = async () => {
    const repos: OverlayRepo[] = picked.map((row) => ({ repo: row.repo, branch: row.branch }));
    const job = await launch.run(() => api.startTemporaryOverlay("", repos, {}));
    if (!job) return;
    watchJob(job.id, { title: "Temporary overlay", description: "The stack now runs from it. End it when you are done" });
    onOpenChange(false);
  };

  return (
    <>
      <Dialog open={open} onOpenChange={(next) => {
        if (launch.running) return;
        onOpenChange(next);
      }}>
        <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>New temporary overlay</DialogTitle>
            <DialogDescription>
              Runs the stack from a branch. Ending it, or switching to another run, goes back and removes its worktrees.
              Your current work is not touched.
            </DialogDescription>
          </DialogHeader>
          {names.error && <p className="text-sm text-destructive">{names.error}</p>}
          <OverlaySources onPick={(source) => setRows(source.repos)} />
          <div className="flex flex-col gap-3">
            {rows.map((row, index) => (
              <div key={index} className="grid grid-cols-[minmax(0,10rem)_minmax(0,1fr)_auto] items-start gap-2">
                <select
                  aria-label={rows.length > 1 ? `Repo ${index + 1}` : "Repo"}
                  className="h-9 min-w-0 rounded-md border border-input bg-transparent px-2 font-mono text-xs"
                  value={row.repo}
                  onChange={(e) => edit(index, { repo: e.target.value, branch: "" })}
                >
                  <option value="">Choose a repo</option>
                  {free(row.repo).map((repo) => <option key={repo} value={repo}>{repo}</option>)}
                </select>
                {row.repo ? (
                  <BranchPicker key={row.repo} repo={row.repo} value={row.branch} onChange={(branch) => edit(index, { branch })} />
                ) : <span className="pt-2 text-xs text-muted-foreground">Pick a repo, then its branch</span>}
                {rows.length > 1 ? (
                  <Button type="button" variant="ghost" size="icon-sm" aria-label={`Remove repo ${index + 1}`}
                    onClick={() => setRows((prev) => prev.filter((_, i) => i !== index))}>
                    <X aria-hidden="true" />
                  </Button>
                ) : <span />}
              </div>
            ))}
            <Button type="button" variant="outline" size="sm" className="w-fit" disabled={!canAdd}
              onClick={() => setRows((prev) => [...prev, { repo: "", branch: "" }])}>
              <Plus aria-hidden="true" />
              Add another repo
            </Button>
          </div>
          {launch.error && <p role="alert" className="text-sm text-destructive [overflow-wrap:anywhere]">{launch.error}</p>}
          <DialogFooter className="sm:justify-between">
            <Button variant="ghost" disabled={launch.running}
              onClick={() => {
                setEditing(true);
                onOpenChange(false);
              }}>
              More options…
            </Button>
            <div className="flex flex-col-reverse gap-2 sm:flex-row">
              <Button variant="outline" disabled={launch.running} onClick={() => onOpenChange(false)}>Cancel</Button>
              <Button disabled={!ready} onClick={() => void start()}>{launch.running ? "Starting…" : "Start"}</Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <OverlayDialog
        title="New temporary overlay"
        open={editing}
        onOpenChange={setEditing}
        onSaved={() => undefined}
        prefill={{ repos: picked.map((row) => ({ repo: row.repo, branch: row.branch })), temporary: true }}
      />
    </>
  );
}

/** Ends a temporary overlay: asks first when its worktrees have local changes. */
export function EndTemporaryOverlayButton({ id, returnTo, active }: { id: string; returnTo: string; active: boolean }) {
  if (!can("OverlayService.EndTemporary")) return null;
  const back = active ? `Goes back to ${returnTo || "the main checkouts"}, then removes` : "Removes";
  return (
    <WorktreeRemovalDialog
      label="End temporary overlay"
      title={`End ${id}?`}
      description={`${back} this temporary overlay's worktrees and the overlay. The Git branches stay in the repository.`}
      confirmLabel="End temporary overlay"
      allowEmpty
      cancelLabel={active ? "Keep running" : "Cancel"}
      load={() => api.previewTemporaryEnd(id)}
      remove={(mode, reviews) => api.endTemporaryOverlay(id, mode, reviews)}
    />
  );
}
