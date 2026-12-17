import { can } from "@/lib/host";
import { useEffect, useState } from "react";
import { RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { InputGroupAddon, InputGroupButton } from "@/components/ui/input-group";
import { api, type Branch } from "@/lib/api";
import { basename, timeAgo } from "@/lib/format";
import { useAsync } from "@/lib/useAsync";
import { useActions } from "@/lib/actions";
import { useInlineJob } from "@/lib/inlineJob";
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from "@/components/ui/combobox";

type Props = {
  repo: string;
  value: string;
  onChange: (branch: string) => void;
};

export function BranchPicker({ repo, value, onChange }: Props) {
  const { refreshKey } = useActions();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState(value);
  useEffect(() => setQuery(value), [value]);
  const commit = (text: string) => {
    setQuery(text);
    onChange(text.trim());
  };
  // Loaded on mount, not on open, so a stale worktree is flagged straight away.
  const list = useAsync(() => api.repoBranches(repo), `${repo}\n${refreshKey}`);
  const branches = list.data ?? [];
  const fetch = useInlineJob();
  const prune = useInlineJob();

  const byName = new Map(branches.map((b) => [b.name, b]));
  const typed = query.trim();
  const names = branches.map((b) => b.name);
  const items = typed && !byName.has(typed) ? [typed, ...names] : names;
  const isInUseElsewhere = (name: string) => {
    const info = byName.get(name);
    return !!info && !info.snapshot && info.checkedOutIn.length > 0 && name !== value;
  };
  const stale = branches.filter((b) => !b.snapshot && b.checkedOutIn.some((wt) => wt.missing && !wt.locked));

  return (
    <div className="flex min-w-0 flex-col gap-1">
      <Combobox
        items={items}
        // The selected value is the committed branch. Without it, leaving the
        // input clears the text the user typed.
        value={value || null}
        inputValue={query}
        open={open}
        onOpenChange={setOpen}
        onInputValueChange={commit}
        onValueChange={(next) => {
          if (typeof next === "string" && next) commit(next);
        }}
      >
        <ComboboxInput placeholder="Search or type a branch" aria-label={`Branch for ${repo}`}>
          {can("WorkspaceService.FetchRepo") && (
            <InputGroupAddon align="inline-end">
              <InputGroupButton
                size="icon-xs"
                aria-label={`Fetch ${repo} from origin`}
                title="Fetch from origin"
                aria-busy={fetch.running}
                disabled={fetch.running}
                onClick={() => void fetch.run(() => api.fetchRepo(repo))}
              >
                <RefreshCw aria-hidden="true" className={fetch.running ? "animate-spin" : undefined} />
              </InputGroupButton>
            </InputGroupAddon>
          )}
        </ComboboxInput>
        <ComboboxContent>
          <ComboboxEmpty>{list.loading ? "Loading branches…" : "No matching branches."}</ComboboxEmpty>
          <ComboboxList>
            {(name: string) => {
              const info = byName.get(name);
              return (
                <ComboboxItem key={name} value={name} disabled={isInUseElsewhere(name)} className="items-start">
                  <div className="flex min-w-0 flex-col gap-0.5">
                    <span className="break-all font-mono text-xs">{name}</span>
                    <span className="text-xs text-muted-foreground">{describe(info)}</span>
                  </div>
                </ComboboxItem>
              );
            }}
          </ComboboxList>
        </ComboboxContent>
      </Combobox>
      {stale.length > 0 && (
        <div role="alert" className="flex flex-col gap-2 rounded-md border border-destructive/40 bg-destructive/5 p-2 text-xs">
          <p>
            {stale.length === 1
              ? `${stale[0].name} is held by a worktree whose folder was deleted.`
              : `${stale.length} branches are held by worktrees whose folders were deleted.`}{" "}
            Git still counts them as in use, so they cannot be checked out.
          </p>
          {can("WorkspaceService.PruneWorktrees") && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="w-fit"
              disabled={prune.running}
              onClick={() => void prune.run(() => api.pruneWorktrees(repo))}
            >
              {prune.running ? "Pruning…" : "Prune stale worktrees"}
            </Button>
          )}
          {prune.error && <p className="text-destructive">{prune.error}</p>}
        </div>
      )}
      {list.error && <p className="text-xs text-destructive">{list.error}</p>}
      {fetch.error && <p className="text-xs text-destructive">Fetch failed: {fetch.error}</p>}
    </div>
  );
}

function describe(info: Branch | undefined): string {
  if (!info) return "new branch";
  const parts: string[] = [];
  if (info.snapshot) parts.push("available as a snapshot");
  if (info.checkedOutIn.length > 0) parts.push(`in use by ${holders(info.checkedOutIn)}`);
  if (info.remote) parts.push("origin only");
  parts.push(timeAgo(info.updated));
  return parts.join(" · ");
}

function holders(worktrees: Branch["checkedOutIn"]): string {
  return worktrees
    .map((wt) => {
      const who = wt.overlay ? `overlay ${wt.overlay}` : wt.main ? "main checkout" : basename(wt.path);
      if (wt.locked) return `${who} (${wt.missing ? "folder missing, locked" : "locked"})`;
      return wt.missing ? `${who} (folder deleted)` : who;
    })
    .join(", ");
}
