import { lazy, Suspense, type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { accessProblem, can, dashboardOnly, kind, onEvent, type AccessProblem } from "@/lib/host";
import DashboardApp from "@/components/DashboardApp";
import { readPreference, writePreference } from "@/lib/preferences";
import { EditorProvider } from "@/lib/editor";
import { Activity, Boxes, ClipboardCheck, Folder, GitBranch, Layers, ShieldAlert } from "lucide-react";
import { accentOf, iconOf } from "@/lib/pluginIcons";
import { SidebarTabList, useSidebarNav, type NavTab } from "@/components/SidebarTabs";
import { Button } from "@/components/ui/button";
import { Surface } from "@/components/ui/surface";
import { ErrorDetails } from "@/components/ErrorDetails";
import { api, type ConnectionState } from "@/lib/api";
import { usePluginUpdates } from "@/lib/pluginUpdates";
import { ServerContext, useServerConnection, useServerKey } from "@/lib/serverConnection";
import { errorMessage } from "@/lib/format";
import { ActionsContext, type Perform, type StartJob } from "@/lib/actions";
import { useAsync } from "@/lib/useAsync";
import { useJobList } from "@/lib/useJobList";
import { useMediaQuery } from "@/lib/useMediaQuery";
import { useTheme } from "@/lib/theme";
import { Tabs, TabsContent } from "@/components/ui/tabs";
import { SetupView } from "@/components/SetupView";
import { StackPanel } from "@/components/StackPanel";
import { RunSwitcher } from "@/components/RunSwitcher";
import { JobsContext } from "@/lib/inlineJob";
import { Toaster } from "@/components/ui/sonner";
import { ApprovalRequests } from "@/components/ApprovalRequests";
import { listenForAgentEvents } from "@/lib/agentEvents";
import { ServerConnection, ServerConnectionTrigger } from "@/components/ServerConnection";
import { ServerUpdate, ServerUpdateDialog, ServerVersionNotice } from "@/components/ServerUpdate";
import { Prompts } from "@/components/Prompts";
import { RestartReminder } from "@/components/RestartReminder";
import { ServerUpdateNotice } from "@/components/ServerUpdateNotice";
import { AppUpdateNotice } from "@/components/AppUpdate";
import { PluginUpdateNotice } from "@/components/PluginUpdates";
import { LocalRestartNotice } from "@/components/LocalRestartNotice";
import { RestartsProvider } from "@/lib/restarts";
import { PlacementsContext, PluginsContext, placementKey, usePluginPlacements, type Placed } from "@/plugins/placements";
import { Placement } from "@/plugins/Slot";
import { displayRequested } from "@/plugins/DashboardCards";
import { PluginDialogs } from "@/plugins/dialogs";
import { handleNavigation } from "@/plugins/navigation";

const StackChecks = lazy(() => import("@/components/StackChecks"));
const OverlaysPanel = lazy(() => import("@/components/OverlaysPanel"));
const ReposPanel = lazy(() => import("@/components/ReposPanel"));
const JobsPanel = lazy(() => import("@/components/JobsPanel"));
const SettingsPanel = lazy(() => import("@/components/SettingsPanel"));

function WorkspacePanel({ value, children }: { value: string; children: ReactNode }) {
  return (
    <TabsContent value={value}>
      <Suspense fallback={<p role="status" className="text-sm text-muted-foreground">Loading…</p>}>
        {children}
      </Suspense>
    </TabsContent>
  );
}

// The app's own tabs, in their default order. Settings is not among them: it stays last, wherever the rest go.
const sections: NavTab[] = [
  { key: "stack", value: "stack", name: "Stack", icon: Boxes, section: "stack" },
  { key: "checks", value: "checks", name: "Checks", icon: ClipboardCheck, section: "checks" },
  { key: "overlays", value: "overlays", name: "Overlays", icon: Layers, section: "overlays" },
  { key: "repos", value: "repos", name: "Repos", icon: GitBranch, section: "repos" },
  { key: "jobs", value: "jobs", name: "Jobs", icon: Activity, section: "jobs" },
];

function WorkspaceIdentity({ path, connection, onManageTransports }: {
  path?: string;
  connection?: ConnectionState;
  onManageTransports?: () => void;
}) {
  return (
    <header className="workspace-identity">
      <div className="app-brand">
        <span className="brand-mark" aria-hidden="true"><Layers size={22} strokeWidth={2.3} /></span>
        <span className="brand-name">Stack Orchestrator</span>
      </div>
      {path && (
        <p className="workspace-address" title={path}>
          <Folder size={14} aria-hidden="true" />
          <span className="truncate">{path}</span>
        </p>
      )}
      <ServerConnectionTrigger state={connection} onManageTransports={onManageTransports} />
    </header>
  );
}

// A browser of a web plugin that serves only the dashboard gets just that, and
// none of the app's other calls or screens. So does a browser opened on the
// dashboard's display mode (`?display=1`, for a bookmark on a spare monitor),
// which needs nothing else and should not load it.
export default function App() {
  const problem = accessProblem();
  if (problem) return <AccessError problem={problem} />;
  return dashboardOnly() || (kind === "web" && displayRequested()) ? <DashboardApp /> : <FullApp />;
}

/** Stands in for the app when the browser could not learn what it may see. */
function AccessError({ problem }: { problem: AccessProblem }) {
  return (
    <main className="access-error">
      <Surface render={<section />} className="access-error-card" aria-labelledby="access-error-heading">
        <span className="access-error-icon" aria-hidden="true"><ShieldAlert size={20} /></span>
        <h1 id="access-error-heading" className="access-error-title">
          {problem === "refused" ? "You don't have access" : "Stack Orchestrator couldn't load"}
        </h1>
        <p className="text-sm text-muted-foreground">
          {problem === "refused"
            ? "This server doesn't list you as a viewer, operator or admin. Ask its owner to add you."
            : "The server didn't say what this browser may see, so nothing is shown. Check that the server is running, then try again."}
        </p>
        <div><Button onClick={() => window.location.reload()}>Try again</Button></div>
      </Surface>
    </main>
  );
}

function FullApp() {
  const { state, error } = useServerConnection();
  const theme = useTheme();
  const problem = error ?? state?.error;
  return (
    <ServerConnection state={state}>
      <Prompts />
      <ServerUpdateDialog />
      {state?.status === "connected" && state.update?.required ? (
        <div className="app-shell">
          <WorkspaceIdentity connection={state} />
          <main><ServerUpdate state={state} update={state.update} /></main>
        </div>
      ) : state?.status === "connected" ? (
        <ServerContext.Provider value={state}>
          <WorkspaceApp key={JSON.stringify(state.target)} connection={state} appearance={theme} />
        </ServerContext.Provider>
      ) : (
        <div className="app-shell">
          <WorkspaceIdentity connection={state} />
          <main>
            {problem ? (
              <Surface className="mx-auto grid max-w-lg grid-cols-1 gap-3 p-5">
                <ErrorDetails message={state ? `Couldn’t connect to ${state.label}.` : "Couldn’t check the server connection."} error={problem} />
                {state?.status === "disconnected" && <p role="status" className="text-sm">Trying again automatically…</p>}
                <ServerConnectionTrigger state={state}>Reconnect or switch servers</ServerConnectionTrigger>
              </Surface>
            ) :
              <p role="status" className="text-sm text-muted-foreground">Connecting to the server…</p>}
          </main>
        </div>
      )}
    </ServerConnection>
  );
}

function WorkspaceApp({ connection, appearance }: { connection: ConnectionState; appearance: ReturnType<typeof useTheme> }) {
  const { theme, preference, selectTheme } = appearance;
  const [disconnected, setDisconnected] = useState(false);
  useEffect(() => kind === "web" ? onEvent("connection:lost", () => setDisconnected(true)) : undefined, []);
  const { jobs, finished, watchJob } = useJobList();
  useEffect(() => listenForAgentEvents(), []);
  const [changes, setChanges] = useState(0);
  useEffect(() => onEvent("config:changed", () => setChanges((c) => c + 1)), []);
  useEffect(() => onEvent("annotations.changed", () => setChanges((c) => c + 1)), []);
  const refreshKey = finished + changes;
  const settings = useAsync(api.settings, refreshKey);
  // Plugins with UI take effect when the app next connects; a placement's feature turns it on and off as it goes.
  const pluginUpdates = usePluginUpdates();
  const plugins = pluginUpdates.server.plugins;
  const clientPlugins = pluginUpdates.client.plugins;
  const { known, placements, uiChanges } = usePluginPlacements(plugins, clientPlugins);
  const content = useRef<HTMLElement>(null);
  const [chosenTab, setChosenTab] = useState<string>();
  const setTab = useCallback((value: string) => {
    // Reset the shared pane before the destination can focus a specific job, overlay or update.
    if (content.current) content.current.scrollTop = 0;
    setChosenTab(value);
  }, []);
  const [settingsSection, setSettingsSection] = useState("appearance");
  const [transportsOnly, setTransportsOnly] = useState(false);
  const showTransports = () => {
    setTransportsOnly(true);
    setSettingsSection("plugins");
    setTab("settings");
  };
  const [focusUpdates, setFocusUpdates] = useState(false);
  const reviewPluginUpdates = () => {
    setSettingsSection("updates");
    setTab("settings");
    setFocusUpdates(true);
  };
  // The Settings chunk may still be loading, or the panel may already be open.
  const focusUpdateList = (panel: HTMLDivElement | null) => {
    if (!panel) return;
    panel.focus({ preventScroll: true });
    panel.scrollIntoView({ block: "start" });
    setFocusUpdates(false);
  };
  const [pageParams, setPageParams] = useState<Record<string, string>>({});
  useEffect(() => handleNavigation(({ page, params }) => {
    setPageParams(params ?? {});
    // The app's own screens have no plugin ID in their names.
    if (!page.includes(".")) {
      if (page === "jobs" && params?.job) {
        setJobTarget(params.job);
        setOpenedJob(params.job);
      }
      setTab(page);
      return;
    }
    setTab(`page:${page}`);
  }), [setTab]);
  const headerKey = useServerKey("nav-header");
  const [headerChoice, setHeaderChoice] = useState(() => readPreference(headerKey) ?? "");
  const chooseHeader = (key: string) => {
    writePreference(headerKey, key);
    setHeaderChoice(key);
  };
  const pluginHeader = placements.find((p) => p.slot === "nav.header" && placementKey(p) === headerChoice);
  const [overlayTarget, setOverlayTarget] = useState<string | null>(null);
  const [jobTarget, setJobTarget] = useState<string | null>(null);
  const [openedJob, setOpenedJob] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const wideNavigation = useMediaQuery("(min-width: 860px)");

  const data = settings.data;
  const activeStack = data?.stacks.find((s) => s.id === data.activeStackId);
  const configured = !!data?.workspaceRoot && data.stacks.length > 0;
  const running = jobs.filter((j) => j.status === "running").length;

  const perform: Perform = async (request) => {
    try {
      await request;
      setError(null);
      return true;
    } catch (e) {
      setError(errorMessage(e));
      return false;
    }
  };

  const startJob: StartJob = async (request) => {
    await perform(request.then((job) => {
      setJobTarget(job.id);
      setOpenedJob(job.id);
      setTab("jobs");
    }));
  };

  const onChanged = () => setChanges((c) => c + 1);
  const openOverlay = (id: string) => {
    setOverlayTarget(id);
    setTab("overlays");
  };

  const identity = (path?: string) => pluginHeader
    ? <Placement placement={pluginHeader} props={{ server: { label: connection.label } }} />
    : <WorkspaceIdentity path={path} connection={connection} onManageTransports={configured ? showTransports : undefined} />;
  const defaultTabs: NavTab[] = [
    ...sections,
    ...placements.filter((p) => p.slot === "nav.item").map((item): NavTab => ({
      key: placementKey(item), value: `page:${item.plugin}.${item.page}`, name: item.label, icon: iconOf(item.icon), accent: accentOf(item.accent),
    })),
  ];
  const nav = useSidebarNav(defaultTabs);
  const pages = placements.filter((p) => p.slot === "page");
  // A browser lands on the web plugin's dashboard, once its placements are loaded.
  const tab = chosenTab ?? (kind === "web" && pages.some((p) => placementKey(p) === "web.dashboard") ? "page:web.dashboard" : "stack");

  const approvals = !disconnected && can("ApprovalService.Decide") && <ApprovalRequests />;
  const alert = disconnected ? (
    <Surface role="alert" className="sticky top-0 z-10 mb-4 flex flex-wrap items-center justify-between gap-2 p-3">
      <div className="text-sm">
        <strong>Connection lost</strong>
        <p>Updates have stopped. Reloading clears unsaved changes.</p>
      </div>
      <Button size="sm" onClick={() => window.location.reload()}>Reload to reconnect</Button>
    </Surface>
  ) : (error || settings.error) && (
    <div role="alert" className="mb-4 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive">
      {error ?? settings.error}
    </div>
  );

  return (
    <RestartsProvider>
    <JobsContext.Provider value={jobs}>
      <ActionsContext.Provider value={{ perform, startJob, watchJob, refreshKey, onChanged, openOverlay }}>
        <PluginsContext.Provider value={known}>
        <PlacementsContext.Provider value={placements}>
        <EditorProvider workspaceRoot={data?.workspaceRoot}>
        <Toaster theme={theme} />
        <PluginDialogs />
        <BackgroundPlacements placements={placements} />
        <div className="app-shell">
          {!configured || !data ? (
            <>
              {identity(data?.workspaceRoot)}
              <main>
                {approvals}
                {alert}
                {data ? <SetupView settings={data} /> : settings.loading && <p className="text-sm text-muted-foreground">Loading…</p>}
              </main>
            </>
          ) : (
            <Tabs className="app-tabs" orientation={wideNavigation ? "vertical" : "horizontal"} value={tab} onValueChange={(value) => {
              setOverlayTarget(null);
              setPageParams({});
              setTab(value);
            }}>
              <div className="workspace-rail">
                {identity(data.workspaceRoot)}
                {activeStack && can("OverlayService.Use") && <RunSwitcher settings={data} onShowOverlays={() => openOverlay(data.activeOverlayId)} />}
                <SidebarTabList nav={nav} running={running} pluginUpdates={pluginUpdates.count} />
                <RestartReminder uiChanges={uiChanges} />
                <AppUpdateNotice />
                <LocalRestartNotice connection={connection} />
                <ServerVersionNotice state={connection} />
                <ServerUpdateNotice />
                <PluginUpdateNotice updates={pluginUpdates} onReview={reviewPluginUpdates} />
              </div>
              <main className="workspace-content" ref={content}>
                {approvals}
                {alert}
                <TabsContent value="stack">
                  {activeStack ? (
                    <StackPanel
                      key={JSON.stringify([data.workspaceRoot, activeStack.id])}
                      stack={activeStack}
                      workspaceRoot={data.workspaceRoot}
                      activeOverlayId={data.activeOverlayId}
                      onTagsChanged={settings.reload}
                    />
                  ) : (
                    <p className="text-sm text-muted-foreground">Choose a stack under Settings.</p>
                  )}
                </TabsContent>
                <WorkspacePanel value="checks">
                  {activeStack ? (
                    <StackChecks key={JSON.stringify([data.workspaceRoot, activeStack.id])} stack={activeStack}
                      workspaceRoot={data.workspaceRoot} itemTags={data.checkTags?.[activeStack.id]} onTagsChanged={settings.reload} />
                  ) : (
                    <p className="text-sm text-muted-foreground">Choose a stack in Settings.</p>
                  )}
                </WorkspacePanel>
                <WorkspacePanel value="overlays">
                  <OverlaysPanel key={data.workspaceRoot} target={overlayTarget}
                    workspaceRoot={data.workspaceRoot} itemTags={data.overlayTags} onTagsChanged={settings.reload} />
                </WorkspacePanel>
                <WorkspacePanel value="repos">
                  <ReposPanel key={data.workspaceRoot} workspaceRoot={data.workspaceRoot}
                    itemTags={data.repoTags} onTagsChanged={settings.reload} />
                </WorkspacePanel>
                <WorkspacePanel value="jobs">
                  <JobsPanel key={openedJob} selectedId={jobTarget} onSelect={setJobTarget} />
                </WorkspacePanel>
                <WorkspacePanel value="settings">
                  <SettingsPanel settings={data} theme={preference} onThemeChange={selectTheme}
                    section={settingsSection} onSectionChange={setSettingsSection} pluginUpdates={pluginUpdates}
                    transportsOnly={transportsOnly} onTransportsOnlyChange={setTransportsOnly}
                    updatesPanel={focusUpdates ? focusUpdateList : undefined}
                    header={headerChoice} onHeaderChange={chooseHeader}
                    navigation={{ tabs: nav.ordered, onMove: nav.moveTo, onReset: nav.reset, custom: nav.custom }} />
                </WorkspacePanel>
                {pages.map((page) => (
                  <TabsContent key={placementKey(page)} value={`page:${placementKey(page)}`}>
                    <Placement placement={page} props={{ params: pageParams }} />
                  </TabsContent>
                ))}
              </main>
            </Tabs>
          )}
        </div>
        </EditorProvider>
        </PlacementsContext.Provider>
        </PluginsContext.Provider>
      </ActionsContext.Provider>
    </JobsContext.Provider>
    </RestartsProvider>
  );
}

// Plugins' background placements, mounted while the workspace is open.
function BackgroundPlacements({ placements }: { placements: Placed[] }) {
  return (
    <div hidden>
      {placements.filter((p) => p.slot === "background").map((p) => <Placement key={placementKey(p)} placement={p} props={{}} />)}
    </div>
  );
}
