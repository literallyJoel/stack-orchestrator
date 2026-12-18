import { useEffect, useState, type ReactNode } from "react";
import { RemovalMode, type JobInfo, type WorktreeRemoval } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { useAsync } from "@/lib/useAsync";
import { useInlineJob } from "@/lib/inlineJob";
import { EditorButton, useEditor } from "@/lib/editor";
import { capabilities } from "@/lib/host";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { InlineStatus } from "./InlineStatus";

type Props = {
  label: string;
  title: string;
  icon?: ReactNode;
  disabled?: boolean;
  /** Replaces the text under the title. */
  description?: string;
  /** The button that removes worktrees with no local changes. */
  confirmLabel?: string;
  /** The button that closes the dialog and changes nothing. */
  cancelLabel?: string;
  /** Ending an overlay still has work to do if its worktrees are already gone. */
  allowEmpty?: boolean;
  load: () => Promise<WorktreeRemoval[]>;
  remove: (mode: RemovalMode, reviews: Record<string, string>) => Promise<JobInfo>;
};

export function WorktreeRemovalDialog({
  label, title, icon, disabled, description, confirmLabel = "Remove", cancelLabel = "Keep worktrees", allowEmpty = false, load, remove,
}: Props) {
  const [open, setOpen] = useState(false);
  const [discardReview, setDiscardReview] = useState<WorktreeRemoval[] | null>(null);
  const [editorError, setEditorError] = useState<string | null>(null);
  const editor = useEditor();
  const { refreshKey } = useActions();
  const removal = useInlineJob();
  const status = useAsync(() => open ? load() : Promise.resolve([]), `${open}/${removal.finished}/${refreshKey}`);
  const worktrees = status.data ?? [];
  // Background jobs can replace the preview while the confirmation is open.
  const discard = discardReview === worktrees;
  const changed = worktrees.some((item) => item.modified.length > 0 || item.untracked.length > 0);
  const blocked = worktrees.some((item) => item.blocked);
  const canStash = worktrees.every((item) => item.canStash);
  const busy = removal.running;
  const ready = !status.loading && !status.error && !busy && !blocked && (allowEmpty || worktrees.length > 0);

  useEffect(() => {
    if (removal.succeeded) setOpen(false);
  }, [removal.succeeded]);

  const recheck = () => {
    setDiscardReview(null);
    setEditorError(null);
    removal.reset();
    status.reload();
  };

  const run = async (mode: RemovalMode) => {
    const reviews = Object.fromEntries(worktrees.map(({ path, reviewId }) => [path, reviewId]));
    const job = await removal.run(() => remove(mode, reviews));
    if (!job) status.reload();
  };

  return (
    <Dialog open={open} onOpenChange={(value) => {
      if (busy) return;
      setOpen(value);
      if (value) recheck();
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
            {description ?? "The Git branches stay in the repository. Ignored files are deleted with the worktree."}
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
                    {capabilities.editor && (
                      <EditorButton size="sm" variant="ghost" disabled={busy} path={item.path} onOpenError={setEditorError}>
                        Open in {editor.name}
                      </EditorButton>
                    )}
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
          <Button variant="outline" disabled={busy} onClick={() => setOpen(false)}>{cancelLabel}</Button>
          <Button variant="ghost" disabled={busy || status.loading} onClick={recheck}>Recheck files</Button>
          {changed && discard ? (
            <>
              <Button variant="outline" disabled={busy} onClick={() => setDiscardReview(null)}>Back</Button>
              <Button variant="destructive" disabled={!ready} onClick={() => void run(RemovalMode.DiscardAndRemove)}>
                Discard and remove
              </Button>
            </>
          ) : changed ? (
            <>
              <Button variant="outline" disabled={!ready} onClick={() => setDiscardReview(worktrees)}>Discard files…</Button>
              <Button disabled={!ready || !canStash} onClick={() => void run(RemovalMode.StashAndRemove)}>Stash and remove</Button>
            </>
          ) : (
            <Button variant="destructive" disabled={!ready} onClick={() => void run(RemovalMode.RemoveClean)}>{confirmLabel}</Button>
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
