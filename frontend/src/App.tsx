import { lazy, Suspense, type ReactNode, useEffect, useState } from "react";
import { Events } from "@wailsio/runtime";
import { Activity, Boxes, Folder, GitBranch, Layers, Settings2 } from "lucide-react";
import { api } from "@/lib/api";
import { useServerConnection } from "@/lib/serverConnection";
import { errorMessage } from "@/lib/format";
import { ActionsContext, type Perform, type StartJob } from "@/lib/actions";
import { useAsync } from "@/lib/useAsync";
import { useJobList } from "@/lib/useJobList";
import { useMediaQuery } from "@/lib/useMediaQuery";
import { useTheme } from "@/lib/theme";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { SetupView } from "@/components/SetupView";
import { StackPanel } from "@/components/StackPanel";
import { RunSwitcher } from "@/components/RunSwitcher";
import { JobsContext } from "@/lib/inlineJob";
import { Toaster } from "@/components/ui/sonner";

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

const sections = [
  { id: "stack", name: "Stack", icon: Boxes },
  { id: "overlays", name: "Overlays", icon: Layers },
  { id: "repos", name: "Repos", icon: GitBranch },
  { id: "jobs", name: "Jobs", icon: Activity },
  { id: "settings", name: "Settings", icon: Settings2 },
];

function WorkspaceIdentity({ path }: { path?: string }) {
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
    </header>
  );
}

export default function App() {
  const { state, error } = useServerConnection();
  const theme = useTheme();
  const problem = error ?? state?.error;
  if (state?.status !== "connected") {
    return (
      <div className="app-shell">
        <WorkspaceIdentity />
        <main>
          {problem ? <p role="alert" className="text-sm text-destructive">{problem}</p> :
            <p role="status" className="text-sm text-muted-foreground">Connecting to the server…</p>}
        </main>
      </div>
    );
  }
  return <WorkspaceApp appearance={theme} />;
}

function WorkspaceApp({ appearance }: { appearance: ReturnType<typeof useTheme> }) {
  const { theme, preference, selectTheme } = appearance;
  const { jobs, finished, watchJob } = useJobList();
  const [changes, setChanges] = useState(0);
  useEffect(() => Events.On("config:changed", () => setChanges((c) => c + 1)), []);
  const refreshKey = finished + changes;
  const settings = useAsync(api.settings, refreshKey);
  const [tab, setTab] = useState("stack");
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

  const alert = (error || settings.error) && (
    <div role="alert" className="mb-4 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive">
      {error ?? settings.error}
    </div>
  );

  return (
    <JobsContext.Provider value={jobs}>
      <ActionsContext.Provider value={{ perform, startJob, watchJob, refreshKey, onChanged, openOverlay }}>
        <Toaster theme={theme} />
        <div className="app-shell">
          {!configured || !data ? (
            <>
              <WorkspaceIdentity path={data?.workspaceRoot} />
              <main>
                {alert}
                {data ? <SetupView settings={data} /> : settings.loading && <p className="text-sm text-muted-foreground">Loading…</p>}
              </main>
            </>
          ) : (
            <Tabs className="app-tabs" orientation={wideNavigation ? "vertical" : "horizontal"} value={tab} onValueChange={(value) => {
              setOverlayTarget(null);
              setTab(value);
            }}>
              <div className="workspace-rail">
                <WorkspaceIdentity path={data.workspaceRoot} />
                {activeStack && <RunSwitcher settings={data} onShowOverlays={() => openOverlay(data.activeOverlayId)} />}
                <TabsList className="app-tab-list" aria-label="Workspace sections">
                  {sections.map(({ id, name, icon: Icon }) => (
                    <TabsTrigger key={id} value={id} className="app-tab" data-section={id}>
                      <Icon aria-hidden="true" />
                      {name}
                      {id === "jobs" && running > 0 && (
                        <span className="job-count" aria-label={`${running} running`}>{running}</span>
                      )}
                    </TabsTrigger>
                  ))}
                </TabsList>
              </div>
              <main className="workspace-content">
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
                  <SettingsPanel settings={data} theme={preference} onThemeChange={selectTheme} />
                </WorkspacePanel>
              </main>
            </Tabs>
          )}
        </div>
      </ActionsContext.Provider>
    </JobsContext.Provider>
  );
}
