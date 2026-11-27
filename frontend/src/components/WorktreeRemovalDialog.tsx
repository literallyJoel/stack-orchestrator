import { useEffect, useState, type ReactNode } from "react";
import { api, RemovalMode, type JobInfo, type WorktreeRemoval } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { useAsync } from "@/lib/useAsync";
import { useInlineJob } from "@/lib/inlineJob";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { InlineStatus } from "./InlineStatus";

type Props = {
  label: string;
  title: string;
  icon?: ReactNode;
  disabled?: boolean;
  load: () => Promise<WorktreeRemoval[]>;
  remove: (mode: RemovalMode, reviews: Record<string, string>) => Promise<JobInfo>;
};

export function WorktreeRemovalDialog({ label, title, icon, disabled, load, remove }: Props) {
  const [open, setOpen] = useState(false);
  const [discard, setDiscard] = useState(false);
  const [editorError, setEditorError] = useState<string | null>(null);
  const { refreshKey } = useActions();
  const removal = useInlineJob();
  const status = useAsync(() => open ? load() : Promise.resolve([]), `${open}/${removal.finished}/${refreshKey}`);
  const worktrees = status.data ?? [];
  const changed = worktrees.some((item) => item.modified.length > 0 || item.untracked.length > 0);
  const blocked = worktrees.some((item) => item.blocked);
  const canStash = worktrees.every((item) => item.canStash);
  const busy = removal.running;
  const ready = !status.loading && !status.error && !busy && !blocked && worktrees.length > 0;

  useEffect(() => {
    if (removal.succeeded) setOpen(false);
    if (removal.finished) setDiscard(false);
  }, [removal.finished, removal.succeeded]);

  const run = (mode: RemovalMode) => {
    const reviews = Object.fromEntries(worktrees.map(({ path, reviewId }) => [path, reviewId]));
    return removal.run(() => remove(mode, reviews));
  };

  return (
    <Dialog open={open} onOpenChange={(value) => {
      if (busy) return;
      setOpen(value);
      setDiscard(false);
      setEditorError(null);
      if (value) {
        removal.reset();
        status.reload();
      }
    }}>
      <DialogTrigger render={
        <Button size={icon ? "icon-sm" : "sm"} variant={icon ? "ghost" : "outline"}
          aria-label={label} title={label} disabled={disabled || busy} />
      }>
        {icon ?? label}
      </DialogTrigger>
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            The Git branches stay in the repository. Ignored files are deleted with the worktree.
          </DialogDescription>
        </DialogHeader>
        {status.loading && <InlineStatus text="Checking files…" busy />}
        {busy && <InlineStatus text="Removing worktrees…" busy />}
        {status.error && <p role="alert" className="text-sm text-destructive">{status.error}</p>}
        {removal.error && <p role="alert" className="text-sm text-destructive">{removal.error}</p>}
        {editorError && <p role="alert" className="text-sm text-destructive">{editorError}</p>}
        {!status.loading && !status.error && worktrees.length === 0 && (
          <p className="text-sm text-muted-foreground">There are no worktrees on disk.</p>
        )}
        {worktrees.length > 0 && (
          <ul className="divide-y rounded-md border">
            {worktrees.map((item) => (
              <li key={item.path} className="flex flex-col gap-2 p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="min-w-0">
                    <p className="text-sm font-medium">{item.repo}</p>
                    <p className="break-all font-mono text-xs text-muted-foreground">{item.path}</p>
                  </div>
                  <div className="flex flex-wrap gap-1">
                    <Button size="sm" variant="ghost" disabled={busy} onClick={() => {
                      setEditorError(null);
                      void api.openInVSCode(item.path).catch((error: unknown) => setEditorError(errorMessage(error)));
                    }}>
                      Open in VS Code
                    </Button>
                  </div>
                </div>
                {item.blocked && <p className="text-sm text-destructive">{item.blocked}</p>}
                {item.modified.length + item.untracked.length > 0 ? (
                  <details>
                    <summary className="cursor-pointer text-sm">
                      {item.modified.length} modified · {item.untracked.length} untracked
                    </summary>
                    <FileList label="Modified" files={item.modified} />
                    <FileList label="Untracked" files={item.untracked} />
                  </details>
                ) : (
                  <p className="text-xs text-muted-foreground">Clean</p>
                )}
              </li>
            ))}
          </ul>
        )}
        {changed && !blocked && (
          <p className={discard ? "text-sm text-destructive" : "text-sm text-muted-foreground"}>
            {discard
              ? "This permanently discards the modified and untracked files in the listed worktrees."
              : canStash
                ? "Stash and remove saves modified and untracked files in Git’s stash list before removing the worktrees."
                : "Resolve the merge conflicts to save these changes in a stash."}
          </p>
        )}
        <DialogFooter className="sm:flex-wrap">
          <Button variant="outline" disabled={busy} onClick={() => setOpen(false)}>Keep worktrees</Button>
          <Button variant="ghost" disabled={busy || status.loading} onClick={() => {
            setDiscard(false);
            status.reload();
          }}>Recheck files</Button>
          {changed && discard ? (
            <>
              <Button variant="outline" disabled={busy} onClick={() => setDiscard(false)}>Back</Button>
              <Button variant="destructive" disabled={!ready} onClick={() => void run(RemovalMode.DiscardAndRemove)}>
                Discard and remove
              </Button>
            </>
          ) : changed ? (
            <>
              <Button variant="outline" disabled={!ready} onClick={() => setDiscard(true)}>Discard files…</Button>
              <Button disabled={!ready || !canStash} onClick={() => void run(RemovalMode.StashAndRemove)}>Stash and remove</Button>
            </>
          ) : (
            <Button variant="destructive" disabled={!ready} onClick={() => void run(RemovalMode.RemoveClean)}>Remove</Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function FileList({ label, files }: { label: string; files: string[] }) {
  if (files.length === 0) return null;
  const visible = files.slice(0, 100);
  return (
    <div className="mt-2">
      <p className="font-medium">{label}</p>
      <ul className="max-h-44 overflow-auto break-all font-mono text-xs text-muted-foreground">
        {visible.map((file) => <li key={file}>{file}</li>)}
        {files.length > visible.length && <li>{files.length - visible.length} more files</li>}
      </ul>
    </div>
  );
}
