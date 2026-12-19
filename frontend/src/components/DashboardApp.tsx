import { useEffect, useMemo } from "react";
import { Layers } from "lucide-react";
import { ActionsContext } from "@/lib/actions";
import { JobsContext } from "@/lib/inlineJob";
import { useJobList } from "@/lib/useJobList";
import { dashboardOnly } from "@/lib/host";
import { useTheme } from "@/lib/theme";
import { Toaster } from "@/components/ui/sonner";
import { PlacementsContext, PluginsContext, placementKey, useLivePlugins, usePluginPlacements } from "@/plugins/placements";
import { Placement } from "@/plugins/Slot";
import { DashboardDisplayContext, leaveDisplayAddress } from "@/plugins/DashboardCards";
import "@/plugins/dashboard.css";

const dashboard = "web.dashboard";

/**
 * What a browser shows when the web plugin serves only the dashboard: a
 * header and the dashboard page, with the cards of the plugins that add one. It
 * has no workspace, navigation or settings, and makes only the calls the
 * dashboard needs (pkg/pluginsdk/webaccess/dashboard.go), which are all the web
 * plugin and the server allow.
 *
 * A browser that has the full app gets it too for a display-mode address
 * (`?display=1`), so a monitor loads nothing else; leaving display mode there
 * loads the full app.
 */
export default function DashboardApp() {
  const { theme } = useTheme();
  const { jobs } = useJobList();
  const plugins = useLivePlugins();
  const { known, placements: live } = usePluginPlacements(plugins);
  // Placements of any other slot, such as another plugin's page or background
  // work, are not drawn: they may call what the dashboard may not.
  const placements = useMemo(
    () => live.filter((p) => placementKey(p) === dashboard || p.slot === "dashboard.card"),
    [live],
  );
  const page = placements.find((p) => placementKey(p) === dashboard);
  const display = useMemo(() => ({
    onExit: dashboardOnly() ? undefined : () => window.location.assign(leaveDisplayAddress()),
  }), []);
  useEffect(() => {
    document.title = "Dashboard";
  }, []);

  return (
    <JobsContext.Provider value={jobs}>
      <ActionsContext.Provider value={noActions}>
        <PluginsContext.Provider value={known}>
        <PlacementsContext.Provider value={placements}>
          <Toaster theme={theme} />
          <div className="app-shell" data-mode="dashboard">
            <header className="workspace-identity">
              <div className="app-brand">
                <span className="brand-mark" aria-hidden="true"><Layers size={22} strokeWidth={2.3} /></span>
                <span className="brand-name">Stack Orchestrator</span>
              </div>
              <h1 className="text-sm font-medium text-muted-foreground">Dashboard</h1>
            </header>
            <main className="workspace-content">
              {page ? (
                <DashboardDisplayContext.Provider value={display}>
                  <Placement placement={page} props={{ params: {} }} />
                </DashboardDisplayContext.Provider>
              ) : plugins.error ? (
                <p role="alert" className="text-sm text-destructive">{plugins.error}</p>
              ) : (
                <p role="status" className="text-sm text-muted-foreground">
                  {plugins.loading ? "Loading…" : "The dashboard is not available."}
                </p>
              )}
            </main>
          </div>
        </PlacementsContext.Provider>
        </PluginsContext.Provider>
      </ActionsContext.Provider>
    </JobsContext.Provider>
  );
}

// Nothing here changes the server, so a card's actions have nothing to do. The
// permissions the server gives this mode hide them, and it would refuse them.
const noActions = {
  watchJob: () => undefined,
  perform: async (request: Promise<unknown>) => request.then(() => true, () => false),
  startJob: async () => undefined,
  refreshKey: 0,
  onChanged: () => undefined,
  openOverlay: () => undefined,
};
