import * as Activity from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/activityservice";
import * as AppUpdate from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/appupdateservice";
import * as ClientPlugins from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/clientpluginservice";
import * as Connection from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/connectionservice";
import * as Files from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/filesservice";
import * as Approvals from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/approvalservice";
import * as Jobs from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/jobservice";
import * as Overlays from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/overlayservice";
import * as Plugins from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/pluginservice";
import * as Prompts from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/promptservice";
import * as Server from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/serverservice";
import * as Settings from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/settingsservice";
import * as Stats from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/statsservice";
import * as Stacks from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/stackservice";
import * as Workspace from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/workspaceservice";
import type * as desktop from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/models";
import type * as approvals from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/approvals/models";
import type * as checks from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/checks/models";
import type * as compose from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/compose/models";
import type * as editor from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/editor/models";
import type * as config from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/config/models";
import type * as desktopapi from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktopapi/models";
import type * as jobs from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/jobs/models";
import type * as overlay from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/overlay/models";
import type * as manifest from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest/models";
import type * as server from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/server/models";
import type * as workspace from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/workspace/models";

/**
 * A Go type as the services send it. The bindings allow null for every list
 * and map, because that is how Go sends a nil one; the services always send
 * them empty instead.
 */
type Sent<T> = SentValue<NonNullable<T>>;
type SentValue<T> =
  unknown extends T ? T : // JSON of any shape, such as an annotation
  T extends jobs.Status.$zero ? never :
  T extends string ? `${T}` :
  T extends (infer U)[] ? Sent<U>[] :
  T extends object
    ? string extends keyof T
      ? Record<string, Sent<T[string]>>
      : { [K in keyof T]: Sent<T[K]> }
    : T;

export type Stack = Sent<config.Stack>;
export type Endpoint = Sent<config.Endpoint>;
export type CheckDefinition = Sent<config.Check>;
export type CheckFix = Sent<config.CheckFix>;
export type CheckReport = Sent<checks.Report>;
export type OverlayStep = Sent<config.Step>;
export type OverlayRepo = Sent<config.OverlayRepo>;
export type SettingsView = Sent<server.SettingsView>;
export type TagEdit = Sent<config.TagEdit>;
export type TagMap = Record<string, string[]>;
export type TagKind = "checks" | "overlays" | "repos";
export type FileService = Sent<server.FileService>;
export type RepoStatus = Sent<workspace.RepoStatus>;
export type RepoUpdate = Sent<workspace.CheckoutPreview>;
export type Branch = Sent<workspace.Branch>;
export type Container = Sent<compose.Container>;
export type ServiceView = Sent<server.ServiceView>;
export type StackCheckout = Sent<server.StackCheckout>;
export type GatePoint = Sent<server.GatePoint>;
export type StackStrategies = Sent<server.StackStrategies>;
export type WorktreeStatus = Sent<overlay.RepoStatus>;
export type WorktreeRemoval = Sent<workspace.Removal>;
export type Overlay = Sent<server.OverlayView>;
export type OverlayPreview = Sent<overlay.Preview>;
export type OrphanOverlay = Sent<overlay.Orphan>;
export type OverlayImport = Sent<server.OverlayImport>;
export type ImportRepo = Sent<server.ImportRepo>;
export type JobInfo = Sent<jobs.Info>;
export type JobStatus = JobInfo["status"];
export type Approval = Sent<approvals.Request>;
export type EditorInfo = Sent<editor.Editor>;
export type EditorChoice = Sent<desktop.EditorChoice>;
/** A placement as its manifest has it, where order, hosts and requires may be left out. */
export type PluginPlacement = manifest.Placement;
/** Whether a release newer than the server has been published. */
export type ServerUpdates = Sent<server.UpdateInfo>;
export type PluginOffer = Sent<server.PluginOffer>;
export type PluginInfo = Omit<Sent<server.PluginInfo>, "placements"> & { placements: PluginPlacement[] };

export { Tone } from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/server/models";
export { RemovalMode } from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/workspace/models";

const sent = <T>(call: Promise<T>) => call as Promise<Sent<T>>;

export const api = {
  settings: () => sent(Settings.Get()),
  exportSettings: (includeAutomation: boolean) => Settings.Export(includeAutomation),
  pickFolder: () => sent(Settings.PickFolder()),
  pickComposeFiles: () => sent(Settings.PickComposeFiles()),
  setWorkspaceRoot: (path: string) => Settings.SetWorkspaceRoot(path),
  editTags: (kind: TagKind, stack: string, id: string, edit: TagEdit) => sent(Settings.EditTags(kind, stack, id, edit)),
  composeProfiles: (files: string[]) => sent(Settings.ComposeProfiles(files)),
  describeFiles: (stack: Stack) => sent(Settings.DescribeFiles(stack)),
  saveStack: (stack: Stack) => Settings.SaveStack(stack),
  deleteStack: (id: string) => Settings.DeleteStack(id),
  setActiveStack: (id: string) => Settings.SetActiveStack(id),

  inventory: () => sent(Workspace.Inventory()),
  repoNames: () => sent(Workspace.RepoNames()),
  repoBranches: (repo: string) => sent(Workspace.RepoBranches(repo)),
  fetchRepo: (repo: string) => sent(Workspace.FetchRepo(repo)),
  pruneWorktrees: (repo: string) => sent(Workspace.PruneWorktrees(repo)),
  /** Clones a repository into the workspace, in a folder named after it. */
  cloneRepo: (remote: string) => sent(Workspace.Clone(remote)),
  updateRepo: (repo: string, stash: boolean) => sent(Workspace.Update(repo, stash)),
  /** Fetches every repo. An automatic fetch skips repos whose last fetch failed recently. */
  fetchAllRepos: (auto: boolean) => sent(Workspace.FetchAll(auto)),
  checkpointRepo: (repo: string) => sent(Workspace.Checkpoint(repo)),
  previewWorktreeRemoval: (repo: string, path: string) => sent(Workspace.PreviewWorktreeRemoval(repo, path)),
  removeWorktreeWithMode: (repo: string, path: string, mode: workspace.RemovalMode, reviewId: string) =>
    sent(Workspace.RemoveWorktreeWithMode(repo, path, mode, reviewId)),
  /** Opens a folder in the editor chosen on this computer. */
  openInEditor: (path: string) => Workspace.OpenInEditor(path),
  editor: () => sent(Connection.Editor()),
  setEditor: (id: string) => Connection.SetEditor(id),

  stackStatus: (id: string) => sent(Stacks.Status(id)),
  stackServices: (id: string) => sent(Stacks.Services(id)),
  stackCheckouts: (id: string) => sent(Stacks.Checkouts(id)),
  setStackProfiles: (id: string, profiles: string[]) => Stacks.SetProfiles(id, profiles),
  editServiceTags: (id: string, service: string, edit: TagEdit) => sent(Stacks.EditServiceTags(id, service, edit)),
  stackGates: (id: string) => sent(Stacks.Gates(id)),
  /** Sets the order of the gates at a point; an empty order goes back to the plugins' own. */
  setGateOrder: (id: string, point: string, plugins: string[]) => Stacks.SetGateOrder(id, point, plugins),
  stackStrategies: (id: string) => sent(Stacks.Strategies(id)),
  /** Picks the plugin whose swap strategy replaces a service's containers; "" goes back to recreate. */
  setStrategy: (id: string, service: string, plugin: string) => Stacks.SetStrategy(id, service, plugin),
  setStrategyFallback: (id: string, on: boolean) => Stacks.SetStrategyFallback(id, on),
  /** Why each service's picked strategy cannot run, unless the stack falls back to recreate. */
  unavailableStrategies: (id: string) => sent(Stacks.UnavailableStrategies(id)),
  serviceRepoStatus: (id: string, service: string) => sent(Stacks.ServiceRepoStatus(id, service)),
  serviceUpdates: (id: string) => sent(Stacks.ServiceUpdates(id)),
  fetchServiceRepos: (id: string, service: string) => sent(Stacks.FetchServiceRepos(id, service)),
  updateServiceRepos: (id: string, service: string, repos: RepoStatus[]) =>
    sent(Stacks.UpdateServiceRepos(id, service, repos)),
  updateAndRestart: (id: string, service: string, repos: RepoStatus[]) =>
    sent(Stacks.UpdateAndRestart(id, service, repos)),
  stackUp: (id: string) => sent(Stacks.Up(id)),
  stackUpWithRecreate: (id: string) => sent(Stacks.UpWithRecreate(id)),
  stackDown: (id: string) => sent(Stacks.Down(id)),
  stackBuild: (id: string) => sent(Stacks.Build(id)),
  stackRestart: (id: string, service: string) => sent(Stacks.Restart(id, service)),
  stackLogs: (id: string, service: string) => sent(Stacks.Logs(id, service)),
  editChecks: (id: string, expected: CheckDefinition[], checks: CheckDefinition[]) => Stacks.EditChecks(id, expected, checks),
  checkReport: (id: string) => sent(Stacks.CheckReport(id)),
  runChecks: (id: string) => sent(Stacks.RunChecks(id)),
  fixCheck: (id: string, check: string, report: string, fix: string) => sent(Stacks.FixCheck(id, check, report, fix)),

  overlays: () => sent(Overlays.List()),
  saveOverlay: (id: string, name: string, repos: OverlayRepo[], env: Record<string, string>) =>
    Overlays.Save(id, name, repos, env),
  deleteOverlay: (id: string) => Overlays.Delete(id),
  previewOverlay: (id: string) => sent(Overlays.Preview(id)),
  orphanedOverlays: () => sent(Overlays.Orphans()),
  adoptOverlay: (id: string) => Overlays.Adopt(id),
  activateOverlay: (id: string) => sent(Overlays.Activate(id)),
  deactivateOverlay: () => sent(Overlays.Deactivate()),
  /** Runs the active stack from an overlay, or from the main checkouts when id is "". */
  useOverlay: (id: string) => sent(Overlays.Use(id)),
  /** Moves the main checkouts' branches for these repos into a new overlay. */
  parkInOverlay: (name: string, repos: string[]) => sent(Overlays.Park(name, repos)),
  bringOverlayIntoMain: (id: string) => sent(Overlays.BringIntoMain(id)),
  setOverlayBranch: (id: string, repo: string, branch: string) =>
    sent(Overlays.SetBranch(id, repo, branch)),
  /** Creates a temporary overlay and runs from it. name may be empty, which names it after its first branch. */
  startTemporaryOverlay: (name: string, repos: OverlayRepo[], env: Record<string, string>) =>
    sent(Overlays.StartTemporary(name, repos, env)),
  previewTemporaryEnd: (id: string) => sent(Overlays.PreviewTemporaryEnd(id)),
  /** Returns to the run before the temporary overlay, then removes its worktrees and the overlay. */
  endTemporaryOverlay: (id: string, mode: workspace.RemovalMode, reviewIds: Record<string, string>) =>
    sent(Overlays.EndTemporary(id, mode, reviewIds)),
  keepTemporaryOverlay: (id: string) => Overlays.KeepTemporary(id),
  /** The overlay as text to paste into a chat; steps only when asked for. */
  shareOverlay: (id: string, includeSteps: boolean) => sent(Overlays.Share(id, includeSteps)),
  /** Matches a shared overlay's repos to the workspace's. Changes nothing. */
  previewOverlayImport: (text: string) => sent(Overlays.PreviewImport(text)),
  /** Fetches the branches, then adds the shared overlay as name; its steps only with acceptSteps. */
  importOverlay: (text: string, name: string, acceptSteps: boolean, activate: boolean) =>
    sent(Overlays.Import(text, name, acceptSteps, activate)),
  previewTeardown: (id: string, repos: string[]) => sent(Overlays.PreviewTeardown(id, repos)),
  teardownOverlayWithMode: (id: string, repos: string[], mode: workspace.RemovalMode, reviewIds: Record<string, string>) =>
    sent(Overlays.TeardownWithMode(id, repos, mode, reviewIds)),

  jobs: () => sent(Jobs.List()),
  jobOutput: (id: string) => sent(Jobs.Output(id)),
  cancelJob: (id: string) => Jobs.Cancel(id),

};

export const approvalApi = {
  pending: () => sent(Approvals.Pending()),
  decide: (id: string, approve: boolean) => Approvals.Decide(id, approve),
};

export const statsApi = {
  /** Measures the active stack, which an empty ID names, and the host. */
  snapshot: () => sent(Stats.Snapshot("")),
  /** While on, the server sends "stats.sample" every few seconds to this connection. */
  watch: (on: boolean) => Stats.Watch(on),
  /** The host's and the stack's last windowSeconds of samples (0 for a day), in columns. */
  history: (stackID: string, windowSeconds: number) => sent(Stats.History(stackID, windowSeconds)),
  health: (stackID: string) => sent(Stats.Health(stackID)),
  attention: () => sent(Stats.Attention()),
  diskUsage: () => Stats.DiskUsage(),
  /** Only admins may. */
  pruneDocker: (volumes: boolean) => sent(Stats.PruneDocker(volumes)),
  endpoints: (stackID: string) => sent(Stats.Endpoints(stackID)),
  running: (stackID: string) => sent(Stats.Running(stackID)),
  stacksOverview: () => sent(Stats.StacksOverview()),
};

// Moving from a hover card to its dialog should reuse even an in-flight
// request. Keep only the most recent range and let failed requests retry.
function notesReader(read: typeof Server.ReleaseNotes) {
  let last: { key: string; expires: number; request: ReturnType<typeof load> } | undefined;
  const load = (plugin: string, from: string, to: string) => sent(read(plugin, from, to));
  return (plugin: string, from: string, to: string) => {
    const key = JSON.stringify([plugin, from, to]);
    if (last?.key === key && Date.now() < last.expires) return last.request;
    const request = load(plugin, from, to);
    last = { key, expires: Date.now() + 60_000, request };
    request.catch(() => { if (last?.request === request) last = undefined; });
    return request;
  };
}

export const serverApi = {
  info: () => sent(Server.Info()),
  /** Only admins may ask. */
  updates: () => sent(Server.Updates()),
  notes: notesReader(Server.ReleaseNotes),
  /** Installs the latest release in place of the server, which restarts on it once it has answered. Only admins may. */
  update: () => sent(Server.Update()),
};

export const activityApi = {
  recent: (limit: number) => sent(Activity.Recent(limit)),
};

export const pluginApi = {
  list: () => Plugins.List() as Promise<PluginInfo[]>,
  /** Calls a plugin method, <id>.<Method>, for the UI SDK. */
  call: (method: string, args: unknown[]) => Plugins.Call(method, args),
  /** Opens a terminal window running a shell command on the server, over SSH when it is remote. */
  openTerminal: (command: string) => Plugins.OpenTerminal(command),
  enable: (id: string) => Plugins.Enable(id),
  disable: (id: string) => Plugins.Disable(id),
  /** Compatible new installs and updates, keyed by plugin ID. */
  offers: () => sent(Plugins.Offers()),
  install: (id: string, version: string) => Plugins.Install(id, version),
  /** Stops an enabled plugin and starts it again, which applies settings it reads only as it starts. */
  restart: (id: string) => Plugins.Restart(id),
  /** What stops working in other plugins if this one is disabled. */
  dependents: (id: string) => sent(Plugins.Dependents(id)),
  logs: (id: string, lines: number) => sent(Plugins.Logs(id, lines)),
  /** The plugin's settings; each secret that is set comes back as "[hidden]", and sending that back keeps it. */
  settings: (id: string) => sent(Plugins.Settings(id)),
  setSettings: (id: string, values: Record<string, unknown>) => Plugins.SetSettings(id, values),
};

/** The calls the Plugins page makes for a group of plugins: the server's, or this computer's. */
export type PluginGroupApi = Pick<typeof pluginApi, "list" | "offers" | "install" | "enable" | "disable" | "restart" | "dependents" | "logs" | "settings" | "setSettings">;

/** The plugins installed on this computer, whose desktop parts the app runs. */
export const clientPluginApi = {
  list: () => ClientPlugins.List() as Promise<PluginInfo[]>,
  enable: (id: string) => ClientPlugins.Enable(id),
  disable: (id: string) => ClientPlugins.Disable(id),
  restart: (id: string) => ClientPlugins.Restart(id),
  dependents: (id: string) => sent(ClientPlugins.Dependents(id)),
  logs: (id: string, lines: number) => sent(ClientPlugins.Logs(id, lines)),
  settings: (id: string) => sent(ClientPlugins.Settings(id)),
  setSettings: (id: string, values: Record<string, unknown>) => ClientPlugins.SetSettings(id, values),
  /** The catalogue's versions, oldest first, of the plugins with a desktop part built for this computer. */
  available: () => sent(ClientPlugins.Available()),
  offers: () => sent(ClientPlugins.Offers()),
  install: (id: string, version: string) => ClientPlugins.Install(id, version),
  /** Installs the newest version this app supports and turns it on: Install and Update for a server that needs the plugin. */
  installCompatible: (id: string) => ClientPlugins.InstallCompatible(id),
  /** What updating the app to a release would stop working, or null when nothing. */
  appUpdate: (version: string) => ClientPlugins.AppUpdate(version),
};

/** Whether a release newer than this app has been published. */
export type AppUpdates = desktop.AppUpdates;

export const appUpdateApi = {
  /** What the last check, at start and every 6 hours, found. */
  state: () => AppUpdate.State(),
  notes: notesReader(AppUpdate.ReleaseNotes),
  check: () => AppUpdate.Check(),
  /** Replaces the app with a release, such as 1.4.0, then starts it again. */
  install: (version: string) => AppUpdate.Install(version),
};

export type ConnectionState = desktop.ConnectionState;
/** Each step of updating the connected server, as it goes. */
export type ServerUpdateProgress = Sent<desktop.ServerUpdateProgress>;
/** A saved server: the transport that reaches it, and that transport's own settings for it. */
export type Target = desktop.Target;

export const connectionApi = {
  state: () => Connection.State(),
  useLocal: () => Connection.UseLocal(),
  /** The saved servers on other computers. */
  servers: () => sent(Connection.Servers()),
  saveServer: (server: Target) => Connection.SaveServer(server),
  useServer: (id: string): Promise<void> => Connection.UseServer(id),
  deleteServer: (id: string) => Connection.DeleteServer(id),
  cancelConnect: () => Connection.CancelConnect(),
  /** Makes the connected server run this app's build, then reconnects, sending server-update:progress at each step. */
  updateServer: () => sent(Connection.UpdateServer()),
  listFiles: (path: string) => sent(Files.List(path)),
};

/** A question for the user, from the app or a desktop part, such as the ssh plugin's. */
export type Prompt = Sent<desktopapi.Pending>;

export const promptApi = {
  /** The prompts waiting for the user, oldest first. */
  pending: () => sent(Prompts.Pending()),
  /** Answers a prompt; the answer goes only to whoever asked. */
  answer: (id: string, answer: string) => Prompts.Answer(id, answer),
  cancel: (id: string) => Prompts.Cancel(id),
};
