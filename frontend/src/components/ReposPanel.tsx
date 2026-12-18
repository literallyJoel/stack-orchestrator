import { useServerKey } from "@/lib/serverConnection";
import { useEffect, useId, useState } from "react";
import { AlertTriangle, ArrowDownToLine, ArrowUpRight, Bookmark, ChevronRight, Code, GitBranch, GitCommitHorizontal, RotateCw, Search, Trash2 } from "lucide-react";
import { api, type RepoStatus } from "@/lib/api";
import { basename, overlayElementId } from "@/lib/format";
import { useAsync } from "@/lib/useAsync";
import { useActions } from "@/lib/actions";
import { Slot, SlotPlacements } from "@/plugins/Slot";
import type { RepoItem } from "@/sdk";
import { useMediaQuery, widePanelQuery } from "@/lib/useMediaQuery";
import { EditorButton, useEditor } from "@/lib/editor";
import { can, capabilities } from "@/lib/host";
import { useTagBrowser, type TaggedItem, type TagPanelProps } from "@/lib/useTagBrowser";
import type { TagGroupRow, TagRow } from "@/lib/tags";
import { ItemTags, TagBadges, TaggedList, TagFilters, TagGroupHeading, TagTableCell, tagIndent, tagRowKey } from "./TagBrowser";
import { useInlineJob } from "@/lib/inlineJob";
import {
  ageText,
  attentionRank,
  canFastForward,
  fetchedState,
  repoFilterMatches,
  repoState,
  type RepoFilter,
  type RepoTone,
} from "@/lib/repoState";
import { Badge } from "@/components/ui/badge";
import { Surface } from "@/components/ui/surface";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { type View, ViewChoice, showLabel } from "./Choice";
import { ConfirmButton } from "./ConfirmButton";
import { CheckoutPreview } from "./CheckoutPreview";
import { InlineStatus } from "./InlineStatus";
import { WorktreeRemovalDialog } from "./WorktreeRemovalDialog";

const AUTO_FETCH_WINDOW_MS = 5 * 60 * 1000;
const lastAutoFetch = new Map<string, number>();

const repoFilters = [
  { value: "all", label: "All", title: "All repos", icon: GitBranch },
  { value: "behind", label: "Behind", icon: ArrowDownToLine },
  { value: "changes", label: "Changes", icon: GitCommitHorizontal },
  { value: "problems", label: "Problems", icon: AlertTriangle },
] satisfies { value: RepoFilter; label: string; title?: string; icon: typeof GitBranch }[];
const repoGroups = [
  { label: "Needs attention", includes: repoFilterMatches.problems },
  { label: "Local changes", includes: repoFilterMatches.changes },
  { label: "Behind upstream", includes: repoFilterMatches.behind },
  { label: "Other repos", includes: () => true },
];

export default function ReposPanel(tagProps: TagPanelProps) {
  const tags = useTagBrowser("repos", tagProps);
  const { refreshKey } = useActions();
  const inventory = useAsync(api.inventory, refreshKey);
  const fetchAll = useInlineJob();
  const [view, setView] = useState<View>("browse");
  const [filter, setFilter] = useState<RepoFilter>("all");
  const [query, setQuery] = useState("");
  const [focusDetails, setFocusDetails] = useState(false);
  const detailsId = useId();
  const sideBySide = useMediaQuery(widePanelQuery);

  const workspace = useServerKey(tagProps.workspaceRoot ?? "");
  const runFetch = fetchAll.run;
  const canFetch = can("WorkspaceService.FetchAll") && inventory.data?.some((repo) => repo.hasRemote);
  useEffect(() => {
    if (!canFetch) return;
    const now = Date.now();
    const previous = lastAutoFetch.get(workspace);
    if (previous !== undefined && now - previous < AUTO_FETCH_WINDOW_MS) return;
    lastAutoFetch.set(workspace, now);
    void runFetch(() => api.fetchAllRepos(true));
  }, [workspace, runFetch, canFetch]);
  useEffect(() => {
    if (!focusDetails || view !== "browse") return;
    document.getElementById(detailsId)?.focus();
    setFocusDetails(false);
  }, [detailsId, focusDetails, view]);

  const repos = inventory.data ?? [];
  const now = Date.now() / 1000;
  const needle = query.trim().toLowerCase();
  const visible = repos
    .filter((repo) => tags.matches(repo.name) && repoFilterMatches[filter](repo))
    .filter((repo) => [
      repo.name,
      repo.branch,
      ...tags.searchTerms(repo.name),
      ...repo.worktrees.flatMap(({ branch, overlay }) => [branch, overlay ?? ""]),
    ].some((value) => value.toLowerCase().includes(needle)))
    .sort((a, b) => attentionRank(a) - attentionRank(b) || a.name.localeCompare(b.name));
  const groups = repoGroups.map(({ label }) => ({ label, repos: [] as RepoStatus[] }));
  for (const repo of visible) {
    groups[repoGroups.findIndex(({ includes }) => includes(repo))].repos.push(repo);
  }
  const { select } = tags;
  const { rows: tagRows, selectedRow: selectedTagRow, selected, groupControls } = tags.browse(
    repos, visible, ({ name }) => name, groups.find((group) => group.repos.length > 0)?.repos[0],
  );
  const stale = repos.filter((repo) => repo.hasRemote && fetchedState(repo.fetchedAt, now).stale).length;
  const details = selected && <RepoDetails key={selected.name} id={detailsId} repo={selected} now={now}
    tagEditor={can("SettingsService.EditTags") && (
        <ItemTags name={selected.name} label="Repository tags" {...tags.editorProps(selected.name, selectedTagRow?.path)} />
      )} />;
  const renderRepo = (repo: RepoStatus, isSelected: boolean, path?: string | null, depth?: number) => (
    <CheckoutPreview updates={repo.preview ? [repo.preview] : []} trigger={<button type="button" className="repo-list-item service-list-item" aria-pressed={isSelected}
      style={depth !== undefined ? tagIndent(depth) : undefined}
      onClick={() => { select(repo.name, path); }}>
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className="font-semibold [overflow-wrap:anywhere]">{repo.name}</span>
        <span className="flex min-w-0 flex-wrap items-center gap-1.5">
          <span className="truncate font-mono text-xs text-muted-foreground">{branchLabel(repo)}</span>
          <Slot name="repo.badges" item={repoItem(repo)} />
        </span>
        <TagBadges tags={tags.tagsFor(repo.name)} />
      </span>
      <StateBadge repo={repo} />
      <ChevronRight className="service-list-arrow" size={15} aria-hidden="true" />
    </button>} />
  );

  return (
    <div className="repos-workspace">
      <Surface render={<section />} className="repos-overview" aria-labelledby="repos-heading">
        <header className="repos-overview-header">
          <div className="flex min-w-0 items-center gap-3">
            <span className="repos-mark" aria-hidden="true"><GitBranch size={24} /></span>
            <h1 id="repos-heading" className="page-title">Repos</h1>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="outline" onClick={inventory.reload} disabled={inventory.loading}>
              <RotateCw aria-hidden="true" />Refresh
            </Button>
            {canFetch && (
              <Button onClick={() => void fetchAll.run(() => api.fetchAllRepos(false))} disabled={fetchAll.running}>
                <ArrowDownToLine aria-hidden="true" />Fetch all
              </Button>
            )}
            <SlotPlacements name="repos.actions" props={{}} />
          </div>
        </header>
        {repos.length > 0 && (
          <div className="repos-overview-body">
            <div className="repo-metrics" role="group" aria-label="Filter repos">
              {repoFilters.map((option) => {
                const { value, icon: Icon } = option;
                const count = repos.filter(repoFilterMatches[value]).length;
                return (
                  <button
                    type="button"
                    className="repo-metric"
                    key={value}
                    data-group={value}
                    aria-pressed={filter === value}
                    aria-label={showLabel(option)}
                    aria-description={`${count} repositories`}
                    onClick={() => { setFilter(value); tags.resetGroups(); }}
                  >
                    <Icon size={17} aria-hidden="true" />
                    <strong>{count}</strong>
                    <span>{option.title ?? option.label}</span>
                  </button>
                );
              })}
            </div>
            {stale > 0 && (
              <p className="text-xs text-muted-foreground">
                {stale} {stale === 1 ? "repo has" : "repos have"} stale or missing fetch data.
              </p>
            )}
          </div>
        )}
        {fetchAll.running && <div className="repo-fetch-status"><InlineStatus text="Fetching every repo…" busy /></div>}
      </Surface>

      {fetchAll.error && <p role="alert" className="text-sm text-destructive">{fetchAll.error}</p>}
      {inventory.error && <p role="alert" className="text-sm text-destructive">{inventory.error}</p>}
      {!inventory.data && inventory.loading && (
        <Surface render={<p />} className="px-4 py-5 text-sm text-muted-foreground">Loading repositories…</Surface>
      )}
      {inventory.data && repos.length === 0 && (
        <Surface render={<section />} className="grid gap-1 px-4 py-5">
          <h2 className="font-bold">No repositories found</h2>
          <p className="text-sm text-muted-foreground">Add a Git checkout to the workspace folder and refresh.</p>
        </Surface>
      )}

      {repos.length > 0 && (
        <Surface render={<section />} className="repos-browser" aria-labelledby="repo-browser-heading">
          <div className="repos-toolbar">
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <h2 className="section-title" id="repo-browser-heading">Browse repos</h2>
              <span className="text-sm text-muted-foreground">{visible.length} of {repos.length}</span>
            </div>
            <div className="browser-toolbar-controls">
              <label className="service-search">
                <span className="sr-only">Search repos</span>
                <Search size={16} aria-hidden="true" />
                <Input type="search" placeholder="Find a repo, branch or overlay" value={query} onChange={(e) => { setQuery(e.target.value); tags.resetGroups(); }} />
              </label>
              {tags.availableTags.length > 0 && <TagFilters availableTags={tags.availableTags} selectedTags={tags.activeTags} onTagsChange={tags.filterTags} />}
              <ViewChoice value={view} onChange={setView} label="Repo view" />
            </div>
          </div>
          {visible.length === 0 ? (
            <p className="px-4 py-5 text-sm text-muted-foreground">
              {needle ? "No repos match your search." : "No repos match this filter."}
            </p>
          ) : view === "table" ? (
            <div className="repos-table">
              <RepoTable rows={tagRows ?? visible.map((repo) => ({ kind: "item", path: null, depth: 0, hidden: false, item: {name: repo.name, tags: [], value: repo} }))}
                groupControls={groupControls} now={now} onInspect={(name, path) => {
                select(name, path);
                setView("browse");
                setFocusDetails(true);
              }} />
            </div>
          ) : (
            <div className="repos-browser-body">
              <div className="repos-list">
                {tagRows ? (
                  <TaggedList rows={tagRows} selected={selectedTagRow} groupControls={groupControls} inlineDetails={!sideBySide && details}
                    renderItem={(row, isSelected) => renderRepo(row.item.value, isSelected, row.path, row.depth)} />
                ) : groups.filter((group) => group.repos.length > 0).map((group) => (
                  <section key={group.label} aria-label={group.label}>
                    <h3 className="repos-list-heading">{group.label}</h3>
                    <ul>
                      {group.repos.map((repo) => {
                        const isSelected = selected?.name === repo.name;
                        return (
                          <li key={repo.name}>
                            {renderRepo(repo, isSelected)}
                            {!sideBySide && isSelected && details}
                          </li>
                        );
                      })}
                    </ul>
                  </section>
                ))}
              </div>
              {sideBySide && details}
            </div>
          )}
        </Surface>
      )}
    </div>
  );
}

const toneBadge: Record<RepoTone, "outline" | "default" | "secondary" | "destructive"> = {
  ok: "outline",
  info: "default",
  warn: "secondary",
  danger: "destructive",
};

function StateBadge({ repo, preview = false }: { repo: RepoStatus; preview?: boolean }) {
  const state = repoState(repo);
  const badge = <Badge variant={toneBadge[state.tone]}>{state.label}</Badge>;
  if (!preview || !repo.preview) return badge;
  return <CheckoutPreview updates={[repo.preview]} trigger={<span tabIndex={0} className="w-fit">{badge}</span>} />;
}

function branchLabel(repo: RepoStatus) {
  return repo.error ? "Unreadable" : repo.branch || "Detached HEAD";
}

function FetchedLine({ repo, now }: { repo: RepoStatus; now: number }) {
  if (!repo.hasRemote) {
    return <span className="text-xs text-muted-foreground">No remote, so nothing to fetch</span>;
  }
  const f = fetchedState(repo.fetchedAt, now);
  if (f.never) {
    return <span className="text-xs text-amber-700 dark:text-amber-400">Never fetched, so “behind” is unknown</span>;
  }
  return (
    <span className={`text-xs ${f.stale ? "text-amber-700 dark:text-amber-400" : "text-muted-foreground"}`}>
      Fetched {ageText(f.ago)}
    </span>
  );
}

function RepoDetails({ id, repo, now, tagEditor }: { id: string; repo: RepoStatus; now: number; tagEditor: React.ReactNode }) {
  return (
    <section id={id} tabIndex={-1} className="repo-details" aria-label={`${repo.name} details`} data-problem={repoFilterMatches.problems(repo) || undefined}>
      <header className="repo-detail-header">
        <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
          <h3>{repo.name}</h3>
          <span className="flex flex-wrap items-center gap-1.5">
            <Slot name="repo.badges" item={repoItem(repo)} />
            <StateBadge repo={repo} preview />
          </span>
        </div>
        <p className="flex min-w-0 items-start gap-1.5 font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">
          <GitBranch size={15} className="shrink-0" aria-hidden="true" />{branchLabel(repo)}
        </p>
        <p className="font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">{repo.path}</p>
      </header>
      <div className="repo-detail-body">
        {repo.error ? (
          <p className="flex items-start gap-1.5 text-sm text-destructive [overflow-wrap:anywhere]">
            <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />{repo.error}
          </p>
        ) : (
          <>
            <dl className="repo-sync-stats">
              {repo.upstream && !repo.upstreamGone && <>
                <RepoStat label="Ahead" count={repo.ahead} preview={repo.preview} />
                <RepoStat label="Behind" count={repo.behind} preview={repo.preview} />
              </>}
              <RepoStat label="Local changes" count={repo.changed} preview={repo.preview} />
              {repo.conflicted > 0 && <div><dt>Conflicts</dt><dd>{repo.conflicted}</dd></div>}
            </dl>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <FetchedLine repo={repo} now={now} />
              <RepoActions repo={repo} />
            </div>
          </>
        )}
        {tagEditor}
        <WorktreeList repo={repo.name} worktrees={repo.worktrees} />
      </div>
    </section>
  );
}

function RepoStat({ label, count, preview }: { label: string; count: number; preview?: RepoStatus["preview"] }) {
  const stat = <div tabIndex={count > 0 && preview ? 0 : undefined}><dt>{label}</dt><dd>{count}</dd></div>;
  return <CheckoutPreview updates={count > 0 && preview ? [preview] : []} trigger={stat} />;
}

type WorktreeEntry = RepoStatus["worktrees"][number];

function overlayEntries(worktrees: WorktreeEntry[]): [string, WorktreeEntry][] {
  const byOverlay = new Map<string, WorktreeEntry>();
  for (const w of worktrees) {
    if (w.overlay && !byOverlay.has(w.overlay)) byOverlay.set(w.overlay, w);
  }
  return [...byOverlay];
}

function otherWorktrees(worktrees: WorktreeEntry[]): WorktreeEntry[] {
  return worktrees.filter((w) => !w.overlay);
}

function worktreeSummary(worktrees: WorktreeEntry[]): string {
  const overlays = overlayEntries(worktrees).length;
  const others = otherWorktrees(worktrees).length;
  const parts: string[] = [];
  if (overlays > 0) parts.push(`${overlays} overlay${overlays === 1 ? "" : "s"}`);
  if (others > 0) parts.push(`${others} other`);
  return parts.length > 0 ? parts.join(" · ") : "0";
}

function WorktreeList({ repo, worktrees }: { repo: string; worktrees: WorktreeEntry[] }) {
  const overlays = overlayEntries(worktrees);
  const others = otherWorktrees(worktrees);
  return (
    <section className="grid gap-2 border-t pt-3">
      <h4 className="section-label">Worktrees</h4>
      {worktrees.length === 0 && <p className="text-sm text-muted-foreground">No worktrees.</p>}
      {overlays.length > 0 && (
        <div className="grid gap-1.5">
          <h5 className="text-xs font-semibold text-muted-foreground">Overlay worktrees</h5>
          <ul className="repo-worktree-list divide-y rounded-md border">
            {overlays.map(([id, worktree]) => <OverlayRow key={id} repo={repo} worktree={worktree} id={id} />)}
          </ul>
        </div>
      )}
      {others.length > 0 && (
        <div className="grid gap-1.5">
          <h5 className="text-xs font-semibold text-muted-foreground">Other worktrees</h5>
          <ul className="repo-worktree-list divide-y rounded-md border">
            {others.map((worktree) => <WorktreeRow key={worktree.path} repo={repo} worktree={worktree} />)}
          </ul>
        </div>
      )}
    </section>
  );
}

function WorktreeLine({
  primary,
  secondary,
  status,
  actions,
  error,
}: {
  primary: React.ReactNode;
  secondary: string;
  status?: React.ReactNode;
  actions?: React.ReactNode;
  error?: string | null;
}) {
  return (
    <li className="flex flex-col gap-1 px-3 py-2">
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 flex-col">
          <span className="text-sm font-medium [overflow-wrap:anywhere]">{primary}</span>
          <span className="truncate font-mono text-xs text-muted-foreground" title={secondary}>
            {secondary}
          </span>
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {status}
          {actions}
        </div>
      </div>
      {error && <p className="text-xs text-destructive">{error}</p>}
    </li>
  );
}

function OpenInEditorButton({ path, name, onError }: { path: string; name: string; onError: (message: string | null) => void }) {
  const editor = useEditor();
  if (!capabilities.editor) return null;
  return (
    <EditorButton
      size="icon-sm"
      variant="ghost"
      aria-label={`Open ${name} in ${editor.name}`}
      title={`Open in ${editor.name}`}
      path={path}
      onOpenError={onError}
    >
      <Code aria-hidden="true" />
    </EditorButton>
  );
}

function OverlayRow({ repo, worktree, id }: { repo: string; worktree: WorktreeEntry; id: string }) {
  const [error, setError] = useState<string | null>(null);
  const { openOverlay } = useActions();
  return (
    <WorktreeLine
      primary={(
        <a
          href={`#${encodeURIComponent(overlayElementId(id))}`}
          className="text-link underline decoration-link/40 underline-offset-4 hover:decoration-current"
          onClick={(event) => {
            event.preventDefault();
            openOverlay(id);
          }}
        >
          Overlay {id}
        </a>
      )}
      secondary={worktree.branch || "detached HEAD"}
      status={
        worktree.missing ? (
          <span className="text-xs text-amber-700 dark:text-amber-400">{worktree.locked ? "Folder missing · Locked" : "Folder missing"}</span>
        ) : (
          <Badge variant="secondary">Overlay</Badge>
        )
      }
      actions={
        worktree.missing ? null : (
          <>
            <OpenInEditorButton path={worktree.path} name={id} onError={setError} />
            <Slot name="worktree.actions" item={{ repo, branch: worktree.branch, path: worktree.path }} />
          </>
        )
      }
      error={error}
    />
  );
}

function WorktreeRow({ repo, worktree }: { repo: string; worktree: WorktreeEntry }) {
  const prune = useInlineJob();
  const [error, setError] = useState<string | null>(null);
  const name = basename(worktree.path);
  const branch = worktree.branch || "detached HEAD";

  return (
    <WorktreeLine
      primary={branch}
      secondary={name}
      status={
        worktree.missing ? <span className="text-xs text-amber-700 dark:text-amber-400">{worktree.locked ? "Folder missing · Locked" : "Folder missing"}</span> : null
      }
      actions={
        worktree.missing ? !worktree.locked && can("WorkspaceService.PruneWorktrees") && (
          <Button size="sm" variant="outline" onClick={() => void prune.run(() => api.pruneWorktrees(repo))} disabled={prune.running}>
            Prune
          </Button>
        ) : (
          <>
            <OpenInEditorButton path={worktree.path} name={name} onError={setError} />
            {can("WorkspaceService.RemoveWorktreeWithMode") && (
              <WorktreeRemovalDialog
                label={`Delete worktree ${name}`}
                icon={<Trash2 aria-hidden="true" />}
                title={`Remove worktree ${branch}?`}
                load={async () => [await api.previewWorktreeRemoval(repo, worktree.path)]}
                remove={(mode, reviews) => api.removeWorktreeWithMode(repo, worktree.path, mode, reviews[worktree.path] ?? "")}
              />
            )}
            <Slot name="worktree.actions" item={{ repo, branch: worktree.branch, path: worktree.path }} />
          </>
        )
      }
      error={error ?? prune.error}
    />
  );
}

/** What the repo.actions and repo.badges slots pass their placements. */
function repoItem({ name, path, branch, ahead, behind, changed, conflicted }: RepoStatus): RepoItem {
  return { name, path, branch, ahead, behind, changed, conflicted };
}

function RepoTable({ rows, groupControls, now, onInspect }: {
  rows: TagRow<TaggedItem<RepoStatus>>[];
  groupControls: (group: TagGroupRow) => Omit<React.ComponentProps<typeof TagGroupHeading>, "group">;
  now: number;
  onInspect: (name: string, path: string | null) => void;
}) {
  return (
    <Table containerClassName="shadow-none">
      <TableHeader>
        <TableRow>
          <TableHead>Repo</TableHead>
          <TableHead>Branch</TableHead>
          <TableHead>State</TableHead>
          <TableHead>Fetched</TableHead>
          <TableHead>Worktrees</TableHead>
          <TableHead className="text-right">Actions</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((row) => {
          if (row.kind === "group") return (
            <TableRow key={tagRowKey(row)} inert={row.hidden} data-collapsed={row.hidden || undefined}>
              <TagTableCell colSpan={6} className="p-0"><TagGroupHeading group={row} {...groupControls(row)} /></TagTableCell>
            </TableRow>
          );
          const r = row.item.value;
          return (
            <TableRow key={tagRowKey(row)} inert={row.hidden} data-collapsed={row.hidden || undefined}>
              <TagTableCell style={row.depth > 0 ? tagIndent(row.depth) : undefined}>
                <Button variant="link" size="sm" aria-label={`Inspect ${r.name}`} onClick={() => onInspect(r.name, row.path)}>
                  {r.name}<ArrowUpRight aria-hidden="true" />
                </Button>
                <TagBadges tags={row.item.tags} />
              </TagTableCell>
              <TagTableCell className="font-mono text-xs">{branchLabel(r)}</TagTableCell>
              <TagTableCell>
                <div className="flex flex-wrap items-center gap-1.5">
                  <StateBadge repo={r} preview />
                  <Slot name="repo.badges" item={repoItem(r)} />
                </div>
              </TagTableCell>
              <TagTableCell>
                <FetchedLine repo={r} now={now} />
              </TagTableCell>
              <TagTableCell>{worktreeSummary(r.worktrees)}</TagTableCell>
              <TagTableCell className="text-right">
                {!r.error && <RepoActions repo={r} compact />}
              </TagTableCell>
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}

function RepoActions({ repo, compact = false }: { repo: RepoStatus; compact?: boolean }) {
  return (
    <div className="flex flex-wrap items-center justify-end gap-2">
      <CheckoutActions repo={repo} compact={compact} />
      <Slot name="repo.actions" item={repoItem(repo)} />
    </div>
  );
}

function CheckoutActions({ repo, compact }: { repo: RepoStatus; compact: boolean }) {
  const { watchJob } = useActions();
  const job = useInlineJob();
  const [pending, setPending] = useState("");
  const dirty = repo.changed > 0;

  async function checkpoint() {
    setPending("Checkpointing…");
    const info = await job.run(() => api.checkpointRepo(repo.name));
    if (info) watchJob(info.id, { title: "Checkpoint", description: repo.name });
  }

  async function update() {
    setPending("Updating…");
    const info = await job.run(() => api.updateRepo(repo.name, dirty));
    if (info) watchJob(info.id, { title: "Update", description: `${repo.name} · ${repo.branch}` });
  }

  if (job.running) return <InlineStatus text={pending} busy />;
  if (job.error) {
    return (
      <div className="flex flex-col items-end gap-1">
        <p role="alert" className="max-w-xs text-right text-xs text-destructive">{job.error}</p>
        <Button size="sm" variant="outline" onClick={job.reset}>Dismiss</Button>
      </div>
    );
  }

  const commits = `${repo.behind} commit${repo.behind === 1 ? "" : "s"}`;
  const action = dirty ? "Stash & update" : "Update";
  return (
    <>
      {can("WorkspaceService.Checkpoint") && dirty && !repo.conflicted && (
        <Button
          size={compact ? "icon-sm" : "sm"}
          variant="outline"
          aria-label={`Checkpoint ${repo.name}`}
          title="Save a restore point of the uncommitted changes"
          onClick={() => void checkpoint()}
        >
          <Bookmark aria-hidden="true" />
          {!compact && "Checkpoint"}
        </Button>
      )}
      {can("WorkspaceService.Update") && canFastForward(repo) && (
        <ConfirmButton
          icon={compact ? <ArrowDownToLine aria-hidden="true" /> : undefined}
          label={`${action} ${repo.name}`}
          title={dirty ? `Stash changes and update ${repo.name}?` : `Update ${repo.name}?`}
          description={dirty
            ? `Stashes your changes, including untracked files, fast-forwards ${repo.branch} by ${commits}, then reapplies your changes. Git keeps the stash if there are conflicts or other stashes.`
            : `Fast-forwards ${repo.branch} in your main checkout by ${commits} from upstream.`}
          confirmLabel={action}
          onConfirm={() => void update()}
        />
      )}
    </>
  );
}
