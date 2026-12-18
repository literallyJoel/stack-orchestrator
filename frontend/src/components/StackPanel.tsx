import { useServerKey } from "@/lib/serverConnection";
import { useState, type ReactNode } from "react";
import { Menu } from "@base-ui/react/menu";
import { ArrowUpRight, ChevronDownIcon, ChevronRight, Hammer, Layers, RotateCw, ScrollText, Search } from "lucide-react";
import { api, type Container, type RepoUpdate, type ServiceView, type Stack, type TagEdit } from "@/lib/api";
import { useAsync } from "@/lib/useAsync";
import { useMediaQuery, widePanelQuery } from "@/lib/useMediaQuery";
import { useTagGroups } from "@/lib/useTagGroups";
import { offeredProfiles, summariseStack } from "@/lib/stackSummary";
import { groupedTagRows, matchesTags, tagOptions, tagLabel, tagSuggestionsFor, tagsForItem, type TagGroupRow, type TagRow } from "@/lib/tags";
import { useActions } from "@/lib/actions";
import { can } from "@/lib/host";
import { useServiceLogViewer } from "@/plugins/serviceLogs";
import { Slot } from "@/plugins/Slot";
import { useInlineJob } from "@/lib/inlineJob";
import { canFastForward, repoState } from "@/lib/repoState";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { type View, ViewChoice } from "./Choice";
import { ConfirmButton } from "./ConfirmButton";
import { ErrorDetails } from "./ErrorDetails";
import { ServiceIcon } from "./ServiceIcon";
import { ItemTags, TagBadges, TagFilters, TagGroupHeading, TaggedList, TagTableCell, tagIndent, tagRowKey } from "./TagBrowser";
import { CheckoutPreview } from "./CheckoutPreview";
import { BandStripe } from "@/components/ui/band-stripe";
import { Switch } from "@/components/ui/switch";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Label } from "@/components/ui/label";
import { RunningFrom } from "./RunningFrom";
import { StartButton } from "./StartButton";

type Props = { stack: Stack };
type StackService = ServiceView & {
  tags: string[];
  container?: Container;
  emptyStatus: string;
  overlayOnly: boolean;
  updates: RepoUpdate[];
};
type ServiceTags = Awaited<ReturnType<typeof api.editServiceTags>>;

/** Remount this panel (with a key) when the stack changes. */
export function StackPanel({ stack, workspaceRoot, activeOverlayId, onTagsChanged }: Props & {
  workspaceRoot: string;
  activeOverlayId?: string;
  onTagsChanged: () => void;
}) {
  const { startJob, refreshKey } = useActions();
  const services = useAsync(() => api.stackServices(stack.id), refreshKey);
  const containers = useAsync(() => api.stackStatus(stack.id), refreshKey);
  const serviceUpdates = useAsync(() => api.serviceUpdates(stack.id), refreshKey);
  const [view, setView] = useState<View>("browse");
  const [onlyOverlays, setOnlyOverlays] = useState(false);
  const [query, setQuery] = useState("");
  const pinKey = useServerKey(`stack-service-pins:${JSON.stringify([workspaceRoot, stack.id])}`);
  const [tagUpdate, setTagUpdate] = useState<{ stack: Stack; tags: ServiceTags }>();
  const sideBySide = useMediaQuery(widePanelQuery);
  const error = services.error ?? containers.error;
  const list = services.data ?? [];
  const existing = containers.data ?? [];
  const emptyStatus = containers.data ? "Not created" : containers.loading ? "Checking…" : "Unavailable";
  const serviceTags = tagUpdate?.stack === stack ? tagUpdate.tags : stack.serviceTags;
  const tagSuggestions = tagSuggestionsFor(serviceTags);

  // Overlay branches can define services that don't exist in the base stack.
  const baseNames = new Set(list.map((s) => s.name));
  const overlayOnly: ServiceView[] = [...new Set(existing.map((c) => c.service))]
    .filter((name) => services.data && name && !baseNames.has(name))
    .map((name) => ({ name, image: "", repos: [] }));
  const updatesByService = serviceUpdates.data;
  const allServices: StackService[] = [...list, ...overlayOnly].map((svc) => ({
    ...svc,
    tags: tagsForItem(serviceTags, svc.name),
    container: existing.find((container) => container.service === svc.name),
    emptyStatus,
    overlayOnly: !baseNames.has(svc.name),
    updates: updatesByService && Object.prototype.hasOwnProperty.call(updatesByService, svc.name) ? updatesByService[svc.name] : [],
  }));
  const summary = summariseStack(allServices.map((s) => s.name), existing);
  const availableTags = tagOptions(allServices.flatMap((svc) => svc.tags));
  const groups = useTagGroups(pinKey, availableTags);
  const needle = query.trim().toLowerCase();
  const visible = allServices.filter((svc) =>
    (!onlyOverlays || svc.overlayOnly || Boolean(svc.container?.overlay)) &&
    matchesTags(svc.tags, groups.activeTags) &&
    [svc.name, svc.image, ...svc.repos, ...svc.tags, ...svc.tags.map(tagLabel)]
      .some((value) => value.toLowerCase().includes(needle)),
  );
  const rows: TagRow<StackService>[] = availableTags.length > 0
    ? groupedTagRows(visible, groups.pinned, groups.collapsed)
    : visible.map((service) => ({ kind: "item", item: service, path: null, depth: 0, hidden: false }));
  const { selectedRow: selected, groupControls } = groups.forRows(rows);
  const humaniseName = stack.name === stack.id && stack.name.includes("-");
  const busy = services.loading || containers.loading;

  const viewLogs = useServiceLogViewer(stack.id);
  const actions: Actions = (svc) => {
    const disabled = !svc.container || svc.overlayOnly;
    const composeLogs = () => startJob(api.stackLogs(stack.id, svc.name));
    return {
      restart: () => startJob(api.stackRestart(stack.id, svc.name)),
      disabled,
      logs: viewLogs ? () => viewLogs(svc.name) : composeLogs,
      logsDisabled: !viewLogs && disabled,
      compose: viewLogs ? composeLogs : undefined,
    };
  };

  const saveTags = async (service: string, edit: TagEdit) => {
    if (selected?.item.name === service) groups.select(service, selected.path);
    const updated = await api.editServiceTags(stack.id, service, edit);
    setTagUpdate({ stack, tags: updated });
    onTagsChanged();
  };

  const groupHeading = (group: TagGroupRow) => <TagGroupHeading group={group} {...groupControls(group)} />;

  const details = selected && (
    <ServiceDetails
      key={selected.item.name}
      stackId={stack.id}
      service={selected.item}
      actions={actions}
      tagEditor={can("StackService.EditServiceTags") && (
        <ItemTags name={selected.item.name} label="Service tags" tags={selected.item.tags}
          editor={groups.editorFor(selected.item.name)} suggestions={tagSuggestions}
          onSave={(edit) => saveTags(selected.item.name, edit)} />
      )}
    />
  );

  return (
    <div className="stack-workspace">
      <section className="stack-console" aria-labelledby="active-stack-heading">
        <div className="stack-overview">
          <BandStripe />
          <div>
            <p className="section-label">Active stack</p>
            <h1 id="active-stack-heading" className="stack-heading" data-humanised={humaniseName || undefined}>
              {humaniseName ? stack.name.replace(/-/g, " ") : stack.name}
            </h1>
            <p className="stack-project"><span>Compose project</span> <code>{stack.projectName}</code></p>
          </div>
          <div className="stack-readout">
            <div className="readout-top">
              <span className="section-label">Services online</span>
              {services.data && containers.data && (
                <span className="stack-state" data-state={summary.state}>
                  {summary.state === "partial" ? "Partially running" : summary.label}
                </span>
              )}
            </div>
            {services.data && containers.data ? (
              <>
                <div className="readout-total">{summary.running} <span>/ {summary.total}</span></div>
                <progress className="service-meter" aria-label="Services online" value={summary.running} max={Math.max(summary.total, 1)} />
              </>
            ) : (
              <p className="text-sm">{busy ? "Checking services…" : "Status unavailable"}</p>
            )}
          </div>
        </div>
        <div className="stack-operations">
          {can("StackService.Up") && <StartButton stack={stack} />}
          {can("StackService.Build") && (
            <Button variant="outline" onClick={() => startJob(api.stackBuild(stack.id))}>
              <Hammer aria-hidden="true" />Build
            </Button>
          )}
          {can("StackService.Down") && <ConfirmButton
            label="Stop"
            size="default"
            title={`Stop ${stack.name}?`}
            description="This stops and removes the stack's containers. Volumes are kept."
            confirmLabel="Stop stack"
            confirmVariant="destructive"
            disabled={summary.state === "not-started"}
            onConfirm={() => startJob(api.stackDown(stack.id))}
          />}
          <Slot name="stack.actions" item={{ id: stack.id, name: stack.name, active: true }} />
          <Button variant="ghost" className="ms-auto" title="Refresh stack status" disabled={busy} onClick={() => { services.reload(); containers.reload(); serviceUpdates.reload(); }}>
            <RotateCw aria-hidden="true" />
            {busy ? "Refreshing…" : "Refresh"}
          </Button>
        </div>
        <RunningFrom stack={stack} activeOverlayId={activeOverlayId} />
        {can("StackService.SetProfiles") && <ProfileSwitches stack={stack} />}
      </section>

      <section className="service-browser" aria-labelledby="services-heading">
        <div className="service-toolbar">
          <div className="service-toolbar-heading">
            <h2 id="services-heading" className="section-title">Services</h2>
            {services.data && <span className="text-sm text-muted-foreground">{visible.length} of {allServices.length}</span>}
          </div>
          <label className="service-search">
            <span className="sr-only">Search services</span>
            <Search size={16} aria-hidden="true" />
            <Input
              type="search"
              placeholder="Find a service, repo or tag"
              value={query}
              onChange={(event) => {
                setQuery(event.target.value);
                groups.resetGroups();
              }}
            />
          </label>
        </div>
        <div className="service-options">
          <TagFilters label="Filter services"
            availableTags={availableTags}
            selectedTags={groups.activeTags}
            onTagsChange={groups.filterTags}
            extraCount={Number(onlyOverlays)}
            clearExtra={() => setOnlyOverlays(false)}
            extra={(
              <label className="flex items-center gap-2">
                <input type="checkbox" className="size-4 accent-primary" checked={onlyOverlays} onChange={(event) => {
                  setOnlyOverlays(event.target.checked);
                  groups.resetGroups();
                }} />
                Overlay services only
              </label>
            )}
          />
          <ViewChoice value={view} onChange={setView} label="View" />
        </div>
        {error && (
          <div className="px-4 py-3">
            <ErrorDetails
              message={services.error ? "Couldn’t load services for this stack." : "Couldn’t read container status from Docker. Refresh to try again."}
              error={error}
            />
          </div>
        )}
        {visible.length === 0 ? (
          !services.error && <p className="px-4 py-6 text-sm text-muted-foreground">
            {allServices.length > 0
              ? "No services match your search and filters."
              : services.loading ? "Loading services…" : "This stack defines no services."}
          </p>
        ) : view === "table" ? (
          <div className="service-table">
            <ServiceTable rows={rows} groupHeading={groupHeading} actions={actions} />
          </div>
        ) : (
          <div className="service-browser-body">
            <TaggedList className="service-list" rows={rows} selected={selected} groupControls={groupControls}
              inlineDetails={!sideBySide && details} renderItem={(row, isSelected) => {
                const svc = row.item;
                const { container, updates } = svc;
                return (
                  <CheckoutPreview updates={updates} trigger={<button
                    type="button"
                    className="service-list-item"
                    style={tagIndent(row.depth)}
                    aria-pressed={isSelected}
                    onClick={() => groups.select(svc.name, row.path)}
                  >
                    <ServiceIcon service={svc} />
                    <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                      <span className="truncate font-semibold">{svc.name}</span>
                      {svc.tags.length > 0 && (
                        <span className="truncate text-xs text-muted-foreground">{svc.tags.map(tagLabel).join(" · ")}</span>
                      )}
                      <CheckoutBadges updates={updates} />
                    </span>
                    {(container?.overlay || svc.overlayOnly) && (
                      <Badge variant="outline" className="service-overlay-badge" title={container?.overlay ? `Running from overlay ${container.overlay}` : "Defined by an overlay branch"}>
                        <Layers aria-hidden="true" /><span className="truncate">{container?.overlay || "overlay"}</span>
                      </Badge>
                    )}
                    <ListState service={svc} />
                    <ChevronRight className="service-list-arrow" size={15} aria-hidden="true" />
                  </button>} />
                );
              }} />
            {sideBySide && details}
          </div>
        )}
      </section>
    </div>
  );
}

/** Changes apply the next time the stack starts. */
function ProfileSwitches({ stack }: Props) {
  const { perform, onChanged } = useActions();
  const available = useAsync(() => api.composeProfiles(stack.composeFiles), stack.composeFiles.join("\n"));
  const offered = offeredProfiles(available.data ?? [], stack.profiles);
  if (offered.length === 0) return null;

  const toggle = async (profile: string, on: boolean) => {
    const next = on ? [...stack.profiles, profile] : stack.profiles.filter((p) => p !== profile);
    if (await perform(api.setStackProfiles(stack.id, next))) onChanged();
  };

  const enabled = offered.filter((p) => stack.profiles.includes(p)).length;

  return (
    <Collapsible className="profile-panel">
      <CollapsibleTrigger className="group flex w-full items-center justify-between gap-3 text-left">
        <div className="flex flex-col gap-0.5">
          <p className="text-sm font-bold">Profiles</p>
          <p className="text-xs text-muted-foreground">
            {enabled} of {offered.length} on. Changes apply the next time you Start the stack.
          </p>
        </div>
        <ChevronDownIcon className="size-4 shrink-0 text-muted-foreground transition-transform group-data-[panel-open]:rotate-180" aria-hidden="true" />
      </CollapsibleTrigger>
      <CollapsibleContent className="grid grid-cols-2 gap-x-6 gap-y-3 pt-3 sm:grid-cols-3 lg:grid-cols-4">
        {offered.map((profile) => (
          <div key={profile} className="flex min-w-0 items-center gap-2">
            <Switch
              id={`switch-${profile}`}
              checked={stack.profiles.includes(profile)}
              onCheckedChange={(on) => toggle(profile, on)}
            />
            <Label htmlFor={`switch-${profile}`} className="truncate font-mono text-xs">
              {profile}
            </Label>
          </div>
        ))}
      </CollapsibleContent>
    </Collapsible>
  );
}

type Actions = (svc: StackService) => {
  restart: () => void;
  logs: () => void;
  logsDisabled: boolean;
  compose?: () => void;
  disabled: boolean;
};

function ServiceDetails({ stackId, service, actions, tagEditor }: {
  stackId: string;
  service: StackService;
  actions: Actions;
  tagEditor: ReactNode;
}) {
  const { openOverlay } = useActions();
  const { container, updates, overlayOnly } = service;
  const act = actions(service);
  const overlayId = container?.overlay;
  const viewLogs = <Button size="sm" disabled={act.logsDisabled} onClick={act.logs}><ScrollText aria-hidden="true" />View logs</Button>;

  return (
    <section className="service-details" aria-label={`${service.name} details`}>
      <div className="service-detail-heading">
        <ServiceIcon service={service} />
        <div className="min-w-0">
          <h3>{service.name}</h3>
          <StatusLine service={service} showOverlay={false} />
        </div>
      </div>
      <dl className="service-detail-fields">
        {!overlayOnly && <div><dt>Image</dt><dd>{service.image || "Built locally"}</dd></div>}
        {container?.name && <div><dt>Container</dt><dd>{container.name}</dd></div>}
        {service.repos.length > 0 && <div><dt>Repos</dt><dd>{service.repos.join(", ")}</dd></div>}
        {overlayId && (
          <div>
            <dt>Overlay</dt>
            <dd>
              <button type="button" className="stack-overlay-link" onClick={() => openOverlay(overlayId)}>
                {overlayId}<ArrowUpRight size={13} aria-hidden="true" />
              </button>
            </dd>
          </div>
        )}
      </dl>
      {tagEditor}
      {overlayOnly ? (
        <>
          <p className="text-sm text-muted-foreground">Defined by an overlay branch. Switch back to the main checkouts to remove this service.</p>
          {!act.logsDisabled && viewLogs}
        </>
      ) : (
        <div className="flex flex-wrap gap-2">
          {viewLogs}
          {act.compose && <Button size="sm" variant="outline" disabled={act.disabled} onClick={act.compose}>Compose logs</Button>}
          {can("StackService.Restart") && <Button size="sm" variant="outline" disabled={act.disabled} onClick={act.restart}><RotateCw aria-hidden="true" />Restart</Button>}
          {can("StackService.UpdateServiceRepos") && !act.disabled && service.repos.length > 0 && (
            <ServiceRepoUpdate stackId={stackId} service={service.name} summaries={updates} />
          )}
          <Slot name="service.actions" item={{ stackId, name: service.name }} />
        </div>
      )}
    </section>
  );
}

function ServiceRepoUpdate({ stackId, service, summaries }: { stackId: string; service: string; summaries: RepoUpdate[] }) {
  const { refreshKey, startJob } = useActions();
  const [action, setAction] = useState<"update" | "restart">();
  const repos = useAsync(() => api.serviceRepoStatus(stackId, service), refreshKey);
  const fetch = useInlineJob();
  const updates = (repos.data ?? []).filter((repo) => repo.behind > 0);
  const blocked = updates.filter((repo) => repo.changed > 0 || !canFastForward(repo));
  const disabled = repos.loading || fetch.running || blocked.length > 0;
  const preview = updates.map((repo) => ({
    subjects: [],
    ...summaries.find((summary) => summary.repo === repo.name),
    repo: repo.name,
    behind: repo.behind,
  }));
  const error = fetch.error ?? repos.error;
  const targetLabels = updates.map((repo) => `${repo.name} (${repo.branch})`).join(", ");
  const restart = action === "restart";
  const label = restart ? "Update and restart" : "Update";
  return (
    <>
      {updates.length > 0 && (
        <Dialog open={action !== undefined} onOpenChange={(open) => setAction(open ? "update" : undefined)}>
          <div role="group" aria-label="Update service" className="inline-flex">
            <CheckoutPreview updates={preview} trigger={
              <span tabIndex={disabled ? 0 : undefined}>
                <DialogTrigger render={<Button size="sm" variant="outline" className="rounded-r-none" disabled={disabled} />}>Update</DialogTrigger>
              </span>
            } />
            <Menu.Root modal={false}>
              <Menu.Trigger render={<Button size="sm" variant="outline" className="-ml-px rounded-l-none px-2" disabled={disabled}
                aria-label="Update options" />}>
                <ChevronDownIcon aria-hidden="true" />
              </Menu.Trigger>
              <Menu.Portal>
                <Menu.Positioner sideOffset={5} align="end" className="z-50">
                  <Menu.Popup className="min-w-40 rounded-md border bg-popover p-1 text-sm text-popover-foreground shadow-md">
                    <Menu.Item className="cursor-pointer rounded px-2.5 py-1.5 outline-none data-highlighted:bg-accent data-highlighted:text-accent-foreground"
                      onClick={() => setAction("restart")}>
                      Update and restart
                    </Menu.Item>
                  </Menu.Popup>
                </Menu.Positioner>
              </Menu.Portal>
            </Menu.Root>
          </div>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>{label} {service}?</DialogTitle>
              <DialogDescription>
                Fast-forwards {targetLabels} from upstream{restart ? " and restarts the service after the updates succeed" : ""}.
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button variant="outline" onClick={() => setAction(undefined)}>Cancel</Button>
              <Button disabled={disabled} onClick={() => {
                setAction(undefined);
                const update = restart ? api.updateAndRestart : api.updateServiceRepos;
                void startJob(update(stackId, service, updates));
              }}>{label}</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
      {(repos.data ?? []).some((repo) => repo.hasRemote) && (
        <Button size="sm" variant="ghost" disabled={fetch.running || repos.loading} onClick={() => void fetch.run(() => api.fetchServiceRepos(stackId, service))}>
          {fetch.running ? "Checking…" : "Check for updates"}
        </Button>
      )}
      {blocked.length > 0 && (
        <p className="basis-full text-xs text-muted-foreground">
          Resolve the repo state before updating {blocked.map((repo) => `${repo.name} (${repoState(repo).label.toLowerCase()})`).join(", ")}.
        </p>
      )}
      {error && <p role="alert" className="basis-full text-xs text-destructive">{error}</p>}
    </>
  );
}

function ServiceTable({
  rows,
  groupHeading,
  actions,
}: {
  rows: TagRow<StackService>[];
  groupHeading: (group: TagGroupRow) => ReactNode;
  actions: Actions;
}) {
  return (
    <Table containerClassName="shadow-none">
      <TableHeader>
        <TableRow>
          <TableHead>Service</TableHead>
          <TableHead>Repos</TableHead>
          <TableHead>Image</TableHead>
          <TableHead>Status</TableHead>
          <TableHead className="text-right">Actions</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((row) => {
          if (row.kind === "group") {
            return (
              <TableRow key={tagRowKey(row)} inert={row.hidden} data-collapsed={row.hidden || undefined}>
                <TagTableCell colSpan={5} className="p-0">{groupHeading(row)}</TagTableCell>
              </TableRow>
            );
          }
          const svc = row.item;
          const repoUpdates = svc.updates;
          const act = actions(svc);
          return (
            <TableRow key={tagRowKey(row)} inert={row.hidden} data-collapsed={row.hidden || undefined}>
              <TagTableCell style={row.depth > 0 ? tagIndent(row.depth) : undefined}>
                <div className="flex items-center gap-3">
                  <ServiceIcon service={svc} />
                  <div className="flex flex-col gap-1">
                    <span className="font-medium">{svc.name}</span>
                    <TagBadges tags={svc.tags} />
                    {repoUpdates.length > 0 && (
                      <CheckoutPreview
                        updates={repoUpdates}
                        trigger={<span tabIndex={0} className="w-fit rounded-full focus-visible:outline-2 focus-visible:outline-ring"><CheckoutBadges updates={repoUpdates} /></span>}
                      />
                    )}
                  </div>
                  {svc.overlayOnly && <Badge variant="outline">overlay</Badge>}
                </div>
              </TagTableCell>
              <TagTableCell className="font-mono text-xs">{svc.repos.length > 0 ? svc.repos.join(", ") : "-"}</TagTableCell>
              <TagTableCell className="max-w-48 truncate font-mono text-xs" title={svc.image}>
                {svc.image || "built locally"}
              </TagTableCell>
              <TagTableCell>
                <StatusLine service={svc} />
              </TagTableCell>
              <TagTableCell>
                <div className="flex justify-end gap-2">
                  {can("StackService.Restart") && (
                    <Button
                      size="icon-sm"
                      variant="outline"
                      disabled={act.disabled}
                      aria-label={`Restart ${svc.name}`}
                      title="Restart"
                      onClick={act.restart}
                    >
                      <RotateCw aria-hidden="true" />
                    </Button>
                  )}
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    disabled={act.logsDisabled}
                    aria-label={`Logs for ${svc.name}`}
                    title="Logs"
                    onClick={act.logs}
                  >
                    <ScrollText aria-hidden="true" />
                  </Button>
                </div>
              </TagTableCell>
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}

function CheckoutBadges({ updates }: { updates: RepoUpdate[] }) {
  if (!updates.length) return null;
  return (
    <span className="flex flex-wrap gap-1">
      {updates.filter(({ behind }) => behind > 0).map(({ repo }) => (
        <Badge key={repo} variant="secondary" className="h-auto min-h-5 max-w-full whitespace-normal [overflow-wrap:anywhere]">
          Update available · {repo}
        </Badge>
      ))}
      {updates.some(({ ahead }) => ahead) && <Badge variant="outline">Ahead of upstream</Badge>}
      {updates.some(({ changed }) => changed) && <Badge variant="outline">Changed</Badge>}
    </span>
  );
}

type Health = "healthy" | "starting" | "unhealthy";
const healthLabels: Record<Health, string> = { healthy: "Healthy", starting: "Health check starting", unhealthy: "Unhealthy" };

/** Splits Docker's status, such as "Up 5 seconds (health: starting)", into its uptime and health. */
function splitStatus(status: string): { uptime: string; health?: Health } {
  const match = /^(.*?)\s*\((healthy|unhealthy|health: starting)\)$/.exec(status.trim());
  if (!match) return { uptime: status };
  return { uptime: match[1], health: match[2] === "health: starting" ? "starting" : (match[2] as Health) };
}

/** The short state in the service list: Running, or the health check when it is not passing. */
function ListState({ service }: { service: StackService }) {
  const { container } = service;
  if (!container) return <span className="service-list-state">{service.emptyStatus}</span>;
  const { health } = splitStatus(container.status);
  if (container.state === "running" && (health === "starting" || health === "unhealthy")) {
    return <span className="service-list-state" data-state={health} title={container.status}>{health === "starting" ? "Starting" : "Unhealthy"}</span>;
  }
  return (
    <span className="service-list-state" data-state={container.state} title={container.status}>
      {container.state === "running" ? "Running" : container.state || container.status}
    </span>
  );
}

function StatusLine({ service, showOverlay = true }: { service: StackService; showOverlay?: boolean }) {
  const { container } = service;
  if (!container) {
    return <span className="service-status">{service.emptyStatus}</span>;
  }
  const { uptime, health } = splitStatus(container.status);
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
      <span className="service-status" data-running={container.state === "running" || undefined} title={container.status}>
        {uptime}
      </span>
      {health && <span className="service-health" data-health={health}>{healthLabels[health]}</span>}
      {showOverlay && container.overlay && (
        <Badge variant="outline" className="font-mono" title="Run by the active overlay">
          overlay {container.overlay}
        </Badge>
      )}
    </div>
  );
}
