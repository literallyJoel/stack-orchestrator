import { DeactivateButton } from "./DeactivateButton";
import { useCallback, useEffect, useState } from "react";
import { ArrowUpRight, ChevronDown, ChevronRight, Code, GitBranch, Layers, Search } from "lucide-react";
import { api, type Overlay, type OrphanOverlay, type WorktreeStatus } from "@/lib/api";
import { useAsync } from "@/lib/useAsync";
import { useMediaQuery, widePanelQuery } from "@/lib/useMediaQuery";
import { useTagBrowser, type TagPanelProps } from "@/lib/useTagBrowser";
import { ItemTags, TagBadges, TaggedList, TagFilters, tagIndent } from "./TagBrowser";
import { useActions } from "@/lib/actions";
import { Slot } from "@/plugins/Slot";
import { EditorButton, useEditor } from "@/lib/editor";
import { can, capabilities } from "@/lib/host";
import { overlayElementId, timeAgo } from "@/lib/format";
import { Badge } from "@/components/ui/badge";
import { Surface } from "@/components/ui/surface";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { BranchPicker } from "./BranchPicker";
import { Choice, showLabel } from "./Choice";
import { CheckoutPreview } from "./CheckoutPreview";
import { ConfirmButton } from "./ConfirmButton";
import { ImportOverlayDialog } from "./ImportOverlayDialog";
import { OverlayDialog } from "./OverlayDialog";
import { OverlayPreview } from "./OverlayPreview";
import { ShareOverlayDialog } from "./ShareOverlayDialog";
import { EndTemporaryOverlayButton } from "./TemporaryOverlay";
import { WorktreeRemovalDialog } from "./WorktreeRemovalDialog";

type OverlayFilter = "all" | "attention" | "orphaned";
type OverlayEntry =
  | { kind: "saved"; data: Overlay; changed: number; problems: number }
  | { kind: "orphaned"; data: OrphanOverlay; changed: 0; problems: number };

const filters: { value: OverlayFilter; label: string }[] = [
  { value: "all", label: "All" },
  { value: "attention", label: "Needs attention" },
  { value: "orphaned", label: "Orphaned" },
];

function overlayRepoLabel(count: number) {
  return `${count} ${count === 1 ? "repo" : "repos"}`;
}

function overlayMerged({ repos, worktrees }: Overlay): boolean {
  return repos.length > 0 && repos.every(({ repo, branch }) =>
    worktrees.some((w) => w.repo === repo && w.branch === branch && w.exists && !w.error && w.landing.merged),
  );
}

/** An overlay as the plugins' item slots receive it. */
function overlayItem(overlay: Overlay) {
  return { id: overlay.id, active: overlay.active, repos: overlay.repos.map(({ repo, branch }) => ({ repo, branch })), annotations: overlay.annotations ?? {} };
}

export default function OverlaysPanel({ target, ...tagProps }: TagPanelProps & { target?: string | null }) {
  const tags = useTagBrowser("overlays", tagProps);
  const { filterTags } = tags;
  const { refreshKey } = useActions();
  const overlays = useAsync(api.overlays, refreshKey);
  const orphans = useAsync(api.orphanedOverlays, refreshKey);
  const [filter, setFilter] = useState<OverlayFilter>("all");
  const [query, setQuery] = useState("");
  const [focusTarget, setFocusTarget] = useState<string | null>(target ?? null);
  const sideBySide = useMediaQuery(widePanelQuery);

  const list = overlays.data ?? [];
  const defined = new Set(list.map((overlay) => overlay.id));
  const active = list.find((overlay) => overlay.active);
  const entries: OverlayEntry[] = [
    ...list.map((data) => ({
      kind: "saved" as const,
      data,
      changed: data.worktrees.filter((worktree) => !worktree.error && worktree.changed > 0).length,
      problems: data.worktrees.filter((worktree) => worktree.error).length,
    })),
    ...(orphans.data ?? []).filter(({ id }) => !defined.has(id)).map((data) => ({
      kind: "orphaned" as const,
      data,
      changed: 0 as const,
      problems: data.skipped.length,
    })),
  ];
  const needle = query.trim().toLowerCase();
  const visible = entries.filter((entry) => {
    if (!tags.matches(entry.data.id)) return false;
    if (filter === "orphaned" && entry.kind !== "orphaned") return false;
    if (filter === "attention" && entry.problems === 0 && entry.changed === 0) return false;
    const { id, repos } = entry.data;
    const services = entry.kind === "saved" ? entry.data.services : [];
    return [id, ...repos.flatMap(({ repo, branch }) => [repo, branch]), ...services, ...tags.searchTerms(id)]
      .some((text) => text.toLowerCase().includes(needle));
  });
  const groups = [
    { name: "Active", entries: visible.filter((entry) => entry.kind === "saved" && entry.data.active) },
    { name: "Saved", entries: visible.filter((entry) => entry.kind === "saved" && !entry.data.active) },
    { name: "Orphaned worktrees", entries: visible.filter((entry) => entry.kind === "orphaned") },
  ];
  const { select } = tags;
  const { rows: tagRows, selectedRow: selectedTagRow, selected, groupControls } = tags.browse(
    entries, visible, (entry) => entry.data.id, groups.find((group) => group.entries.length > 0)?.entries[0],
  );
  const selectedEntryId = selected?.data.id;

  const reveal = useCallback((id: string) => {
    select(id);
    setFilter("all");
    filterTags([]);
    setQuery("");
    setFocusTarget(id);
  }, [filterTags, select]);
  useEffect(() => {
    if (target) reveal(target);
  }, [reveal, target]);
  useEffect(() => {
    if (!focusTarget || selectedEntryId !== focusTarget) return;
    const detail = document.getElementById(overlayElementId(focusTarget));
    detail?.focus({ preventScroll: true });
    detail?.scrollIntoView?.({ block: "nearest" });
    setFocusTarget(null);
  }, [focusTarget, selectedEntryId]);

  const reload = () => {
    overlays.reload();
    orphans.reload();
  };
  const renderEntry = (entry: OverlayEntry, isSelected: boolean, path?: string | null, depth?: number) => {
    const id = entry.data.id;
    const previews = entry.kind === "saved"
      ? entry.data.worktrees.flatMap(({ changed, preview }) => (changed > 0 && preview ? [preview] : []))
      : [];
    return <CheckoutPreview updates={previews} trigger={(
      <button
        type="button"
        className="overlay-list-item service-list-item"
        style={depth !== undefined ? tagIndent(depth) : undefined}
        aria-pressed={isSelected}
        onClick={() => { setFocusTarget(null); select(id, path); }}
      >
        <span className="grid min-w-0 flex-1 gap-1">
          <span className="font-semibold [overflow-wrap:anywhere]">{id}</span>
          <span className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
            {overlayRepoLabel(entry.data.repos.length)}
            {entry.kind === "saved" && entry.data.lastActive > 0 && !entry.data.active && (
              <span>· used {timeAgo(entry.data.lastActive)}</span>
            )}
            {entry.kind === "saved" && <Slot name="overlay.badges" item={overlayItem(entry.data)} />}
            {entry.kind === "saved" && entry.data.temporary && <Badge variant="outline">Temporary</Badge>}
            {entry.kind === "saved" && overlayMerged(entry.data) && <Badge variant="outline">Merged</Badge>}
            {entry.changed > 0 && <Badge variant="secondary">{entry.changed} with changes</Badge>}
            {entry.problems > 0 && <Badge variant="destructive">{entry.problems} need attention</Badge>}
          </span>
          <TagBadges tags={tags.tagsFor(id)} />
        </span>
        <ChevronRight className="service-list-arrow" size={15} aria-hidden="true" />
      </button>
    )} />;
  };
  const tagEditor = selected && can("SettingsService.EditTags") && (
    <ItemTags name={selected.data.id} label="Overlay tags" {...tags.editorProps(selected.data.id, selectedTagRow?.path)} />
  );
  const details = selected && (
    <section
      key={selected.data.id}
      className="overlay-details scroll-mt-4"
      id={overlayElementId(selected.data.id)}
      tabIndex={-1}
      aria-label={`${selected.data.id} details`}
      data-kind={selected.kind === "saved" && selected.data.active ? "active" : selected.kind}
    >
      {selected.kind === "saved" ? (
        <OverlayDetails overlay={selected.data} onChanged={reload} tagEditor={tagEditor} />
      ) : (
        <OrphanDetails orphan={selected.data} tagEditor={tagEditor} onAdopted={() => {
          select(selected.data.id, selectedTagRow?.path);
          setFilter("all");
          reload();
        }} />
      )}
    </section>
  );

  return (
    <div className="overlays-workspace">
      <Surface render={<section />} className="overlays-overview" aria-labelledby="overlays-heading">
        <header className="overlays-heading">
          <div className="flex min-w-0 items-center gap-3">
            <span className="overlays-mark" aria-hidden="true"><Layers size={24} /></span>
            <h1 id="overlays-heading" className="page-title">Overlays</h1>
          </div>
          <div className="flex flex-wrap gap-2">
            {can("OverlayService.Import") && <ImportOverlayDialog />}
            {can("OverlayService.Save") && (
              <OverlayDialog trigger="New overlay" title="New overlay" onSaved={(id) => {
                reload();
                reveal(id);
              }} />
            )}
          </div>
        </header>
        {overlays.data && (
          <div className="overlay-active-summary" data-active={active ? true : undefined}>
            <div className="min-w-0">
              <h2 className="section-label">Running from</h2>
              {active ? (
                <button type="button" className="stack-overlay-link" onClick={() => reveal(active.id)}>
                  {active.id}<ArrowUpRight size={15} aria-hidden="true" />
                </button>
              ) : <p className="text-sm font-semibold">Main checkouts</p>}
            </div>
            {active && <span className="text-sm font-semibold">{overlayRepoLabel(active.repos.length)}</span>}
          </div>
        )}
      </Surface>

      {overlays.error && <p role="alert" className="text-sm text-destructive">{overlays.error}</p>}
      {orphans.error && <p role="alert" className="text-sm text-destructive">{orphans.error}</p>}

      {entries.length === 0 ? (
        overlays.loading || orphans.loading ? (
          <Surface render={<p />} className="px-4 py-5 text-sm text-muted-foreground">Loading overlays…</Surface>
        ) : overlays.data && orphans.data && (
          <Surface render={<section />} className="grid gap-1 px-4 py-5">
            <h2 className="font-bold">No overlays yet</h2>
            <p className="text-sm text-muted-foreground">Create an overlay to run selected branches in their own worktrees.</p>
          </Surface>
        )
      ) : (
        <Surface render={<section />} className="overlays-browser" aria-labelledby="overlay-browser-heading">
          <div className="overlays-toolbar">
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <h2 className="section-title" id="overlay-browser-heading">Browse overlays</h2>
              <span className="text-sm text-muted-foreground">{visible.length} of {entries.length}</span>
            </div>
            <label className="service-search">
              <span className="sr-only">Search overlays</span>
              <Search size={16} aria-hidden="true" />
              <Input type="search" placeholder="Find overlay, repo or branch" value={query} onChange={(event) => { setQuery(event.target.value); tags.resetGroups(); }} />
            </label>
          </div>
          <div className="overlays-filters">
            <Choice value={filter} onChange={(value) => { setFilter(value); tags.resetGroups(); }} options={filters} label="Filter overlays" itemLabel={showLabel} />
            {tags.availableTags.length > 0 && <TagFilters availableTags={tags.availableTags} selectedTags={tags.activeTags} onTagsChange={filterTags} />}
          </div>
          {visible.length === 0 ? (
            <p className="px-4 py-5 text-sm text-muted-foreground">
              {needle ? "No overlays match your search." : "No overlays match this filter."}
            </p>
          ) : (
            <div className="overlays-browser-body">
              <div className="overlays-list">
                {tagRows ? (
                  <TaggedList rows={tagRows} selected={selectedTagRow} groupControls={groupControls} inlineDetails={!sideBySide && details}
                    renderItem={(row, isSelected) => renderEntry(row.item.value, isSelected, row.path, row.depth)} />
                ) : groups.filter((group) => group.entries.length > 0).map((group) => (
                  <section key={group.name} aria-label={group.name}>
                    <h3 className="overlays-list-heading">{group.name}</h3>
                    <ul>
                      {group.entries.map((entry) => {
                        const id = entry.data.id;
                        const isSelected = selectedEntryId === id;
                        return (
                          <li key={id}>
                            {renderEntry(entry, isSelected)}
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

function OverlayDetails({ overlay, onChanged, tagEditor }: { overlay: Overlay; onChanged: () => void; tagEditor: React.ReactNode }) {
  const { perform } = useActions();
  const item = overlayItem(overlay);
  return (
    <>
      <header className="overlay-detail-header">
        <div className="flex flex-wrap items-center gap-2">
          <h3>{overlay.id}</h3>
          {overlay.active && <Badge className="overlay-active-badge">Active</Badge>}
          {overlay.temporary && <Badge variant="outline">Temporary</Badge>}
          <Slot name="overlay.badges" item={item} />
        </div>
        <div className="flex flex-wrap gap-2">
          {overlay.temporary && <EndTemporaryOverlayButton id={overlay.id} returnTo={overlay.returnTo ?? ""} active={overlay.active} />}
          {overlay.temporary && can("OverlayService.KeepTemporary") && (
            <Button variant="outline" size="sm" title="Make this a normal overlay that stays after you switch away"
              onClick={() => void perform(api.keepTemporaryOverlay(overlay.id)).then((ok) => ok && onChanged())}>
              Keep as overlay
            </Button>
          )}
          {overlay.active ? <DeactivateButton /> : can("OverlayService.Activate") && <ActivateButton overlay={overlay} />}
          {can("OverlayService.BringIntoMain") && <BringIntoMainButton overlay={overlay} />}
          {can("OverlayService.Save") && <OverlayDialog trigger="Edit" title={`Edit ${overlay.id}`} overlay={overlay} onSaved={onChanged} />}
          {can("OverlayService.Share") && <ShareOverlayDialog overlay={overlay} />}
          <Slot name="overlay.actions" item={item} />
        </div>
      </header>
      <div className="overlay-detail-body">
        <section className="grid gap-1.5">
          <h4 className="section-label">Mapped services</h4>
          {overlay.services.length > 0 ? (
            <div className="flex flex-wrap gap-1.5">
              {overlay.services.map((service) => <Badge key={service} variant="outline" className="overlay-service-badge">{service}</Badge>)}
            </div>
          ) : <p className="text-sm text-muted-foreground">No services mapped to these repos.</p>}
        </section>
        <section className="grid gap-2">
          <div className="flex items-baseline justify-between gap-2">
            <h4 className="section-label">Worktrees</h4>
            <span className="text-xs text-muted-foreground">
              {overlay.worktrees.filter((worktree) => worktree.exists).length} of {overlay.repos.length} created
            </span>
          </div>
          <ul className="grid gap-2">
            {overlay.repos.map(({ repo, branch }) => (
              <li key={repo} className="min-w-0">
                <RepoTile overlayId={overlay.id} repo={repo} branch={branch} status={overlay.worktrees.find((worktree) => worktree.repo === repo)} />
              </li>
            ))}
          </ul>
        </section>
        {tagEditor}
        {!overlay.active && <OverlayManagement overlay={overlay} onChanged={onChanged} />}
      </div>
    </>
  );
}

function OrphanDetails({ orphan, onAdopted, tagEditor }: { orphan: OrphanOverlay; onAdopted: () => void; tagEditor: React.ReactNode }) {
  const { perform } = useActions();
  const [adopting, setAdopting] = useState(false);
  const adopt = async () => {
    setAdopting(true);
    try {
      if (await perform(api.adoptOverlay(orphan.id))) onAdopted();
    } finally {
      setAdopting(false);
    }
  };
  return (
    <>
      <header className="overlay-detail-header">
        <div className="flex flex-wrap items-center gap-2">
          <h3>{orphan.id}</h3>
          <Badge variant="secondary">Orphaned</Badge>
        </div>
        {can("OverlayService.Adopt") && <Button size="sm" disabled={adopting} onClick={() => void adopt()}>{adopting ? "Adopting…" : "Adopt overlay"}</Button>}
      </header>
      <div className="overlay-detail-body">
        <p className="text-sm text-muted-foreground">
          {orphan.fromRecord
            ? "Adopting restores the saved definition, including its steps."
            : "Adopting rebuilds the definition from the worktrees. Add any setup steps afterward."}
        </p>
        <section className="grid gap-2">
          <h4 className="section-label">Discovered worktrees</h4>
          <ul className="grid gap-2">
            {orphan.repos.map(({ repo, branch }) => (
              <li key={repo} className="overlay-worktree">
                <div className="min-w-0">
                  <p className="font-semibold [overflow-wrap:anywhere]">{repo}</p>
                  <p className="flex items-start gap-1.5 font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">
                    <GitBranch size={14} className="shrink-0" aria-hidden="true" />{branch}
                  </p>
                </div>
              </li>
            ))}
          </ul>
        </section>
        {tagEditor}
        {orphan.skipped.length > 0 && (
          <section className="grid gap-1">
            <h4 className="section-label">Skipped folders</h4>
            <ul className="list-disc space-y-1 pl-4 text-sm text-muted-foreground [overflow-wrap:anywhere]">
              {orphan.skipped.map((entry) => <li key={entry}>{entry}</li>)}
            </ul>
          </section>
        )}
      </div>
    </>
  );
}

function OverlayManagement({ overlay, onChanged }: { overlay: Overlay; onChanged: () => void }) {
  const { perform } = useActions();
  const { id, worktrees } = overlay;
  const canDelete = can("OverlayService.Delete");
  const hasWorktrees = worktrees.some((worktree) => worktree.exists);
  const canRemove = hasWorktrees && can("OverlayService.TeardownWithMode");
  if (!canDelete && !canRemove) return null;

  const repos = overlay.repos.map(({ repo }) => repo);
  const remove = canRemove && (
    <WorktreeRemovalDialog
      label="Remove worktrees"
      title={`Remove worktrees for ${id}?`}
      load={() => api.previewTeardown(id, repos)}
      remove={(mode, reviews) => api.teardownOverlayWithMode(id, repos, mode, reviews)}
    />
  );
  const ready = canRemove && overlayMerged(overlay) && worktrees.every((worktree) => worktree.changed === 0);
  const manualRemoval = !ready && remove;
  return (
    <>
      {ready && (
        <section className="overlay-finished" aria-label="Ready to clean up">
          <p className="text-sm">Every branch in this overlay has been merged. You can remove the worktrees when you no longer need them.</p>
          {remove}
        </section>
      )}
      {canDelete ? (
        <Collapsible className="overlay-management">
          <CollapsibleTrigger className="overlay-disclosure group">
            <ChevronDown className="size-4 -rotate-90 transition-transform duration-150 group-data-[panel-open]:rotate-0 motion-reduce:transition-none" aria-hidden="true" />
            Manage overlay
          </CollapsibleTrigger>
          <CollapsibleContent className="flex flex-wrap gap-2 pb-2">
            {manualRemoval}
            <ConfirmButton
              label="Delete overlay"
              title={`Delete overlay ${id}?`}
              description={hasWorktrees
                ? "This removes the overlay definition. Its worktrees on disk are kept."
                : "This removes the overlay definition. Its Git branches are kept."}
              confirmLabel="Delete"
              confirmVariant="destructive"
              onConfirm={async () => {
                if (await perform(api.deleteOverlay(id))) onChanged();
              }}
            />
          </CollapsibleContent>
        </Collapsible>
      ) : manualRemoval}
    </>
  );
}

function BringIntoMainButton({ overlay }: { overlay: Overlay }) {
  const { startJob } = useActions();
  const created = overlay.worktrees.some((worktree) => worktree.exists);
  return (
    <ConfirmButton
      label="Bring into main"
      title={`Bring ${overlay.id} into the main checkouts?`}
      description={"Checks out its branches in the main checkouts, with their uncommitted changes, then removes its worktrees and the overlay. "
        + (overlay.active ? "The stack then runs from the main checkouts, which are on the same branches. " : "")
        + "Each main checkout must have no uncommitted changes of its own."}
      confirmLabel="Bring into main"
      disabled={!created}
      onConfirm={() => startJob(api.bringOverlayIntoMain(overlay.id))}
    />
  );
}

function ActivateButton({ overlay }: { overlay: Overlay }) {
  const { startJob } = useActions();
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button size="sm" />}>Activate</DialogTrigger>
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Activate {overlay.id}?</DialogTitle>
        </DialogHeader>
        <OverlayPreview
          key={overlay.id}
          overlayId={overlay.id}
          onCancel={() => setOpen(false)}
          onActivate={() => {
            setOpen(false);
            void startJob(api.activateOverlay(overlay.id));
          }}
        />
      </DialogContent>
    </Dialog>
  );
}

function RepoTile({
  overlayId,
  repo,
  branch,
  status,
}: { overlayId: string; repo: string; branch: string; status?: WorktreeStatus }) {
  const editor = useEditor();
  return (
    <div className="overlay-worktree">
      <div className="flex min-w-0 flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="text-sm font-semibold [overflow-wrap:anywhere]">{repo}</p>
          <p className="mt-0.5 flex items-start gap-1.5 font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">
            <GitBranch size={14} className="shrink-0" aria-hidden="true" />{branch}
          </p>
          {status?.exists && status.branch !== branch && (
            <p className="mt-1 break-all text-xs text-muted-foreground">Worktree currently on {status.branch}</p>
          )}
        </div>
        {capabilities.editor && status?.exists && (
          <EditorButton
            size="sm"
            variant="ghost"
            aria-label={`Open ${repo} in ${editor.name}`}
            title={`Open in ${editor.name}`}
            path={status.path}
          >
            <Code aria-hidden="true" />
            {editor.choice ? editor.name : "Open"}
          </EditorButton>
        )}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <WorktreeState status={status} />
        {status?.exists && can("OverlayService.SetBranch") && (
          <SwitchBranch
            overlayId={overlayId}
            repo={repo}
            branch={status.branch}
            snapshot={status.snapshot ?? false}
          />
        )}
      </div>
    </div>
  );
}

function WorktreeState({ status }: { status?: WorktreeStatus }) {
  if (status?.error) return <p className="text-xs text-destructive [overflow-wrap:anywhere]">{status.error}</p>;
  if (!status?.exists) return <Badge variant="outline">Not created</Badge>;
  return (
    <div className="flex flex-wrap gap-1.5">
      {status.snapshot && <Badge variant="outline">Snapshot</Badge>}
      {status.landing.merged && <Badge variant="outline" title="Every commit on this branch is on the default branch">Merged</Badge>}
      {status.landing.upstreamGone && <Badge variant="outline" title="The branch it tracked was deleted on origin">Remote branch deleted</Badge>}
      {status.changed > 0 ? (
        <CheckoutPreview updates={status.preview ? [status.preview] : []}
          trigger={<Badge variant="secondary" tabIndex={0}>{status.changed} changed</Badge>} />
      ) : <Badge className="overlay-active-badge">Clean</Badge>}
    </div>
  );
}

function SwitchBranch({ overlayId, repo, branch, snapshot }: { overlayId: string; repo: string; branch: string; snapshot: boolean }) {
  const { startJob } = useActions();
  const [open, setOpen] = useState(false);
  const [next, setNext] = useState(branch);
  const refresh = snapshot && next === branch;

  const save = async () => {
    setOpen(false);
    await startJob(api.setOverlayBranch(overlayId, repo, next));
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(value) => {
        setOpen(value);
        if (value) setNext(branch);
      }}
    >
      <DialogTrigger render={<Button size="sm" variant="outline" />}>Switch branch</DialogTrigger>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {repo} in {overlayId}
          </DialogTitle>
        </DialogHeader>
        <BranchPicker repo={repo} value={next} onChange={setNext} />
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button onClick={save} disabled={!next || (!refresh && next === branch)}>
            {refresh ? "Refresh snapshot" : "Switch"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
