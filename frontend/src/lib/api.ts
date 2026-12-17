import * as Connection from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/connectionservice";
import * as Jobs from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/jobservice";
import * as Overlays from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/overlayservice";
import * as Settings from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/settingsservice";
import * as Stacks from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/stackservice";
import * as Workspace from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/workspaceservice";
import type * as desktop from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/desktop/models";
import type * as compose from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/compose/models";
import type * as config from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/config/models";
import type * as jobs from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/jobs/models";
import type * as overlay from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/overlay/models";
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
export type OverlayStep = Sent<config.Step>;
export type OverlayRepo = Sent<config.OverlayRepo>;
export type SettingsView = Sent<server.SettingsView>;
export type TagMap = Record<string, string[]>;
export type TagKind = "overlays" | "repos";
export type FileService = Sent<server.FileService>;
export type RepoStatus = Sent<workspace.RepoStatus>;
export type RepoUpdate = Sent<workspace.CheckoutPreview>;
export type Branch = Sent<workspace.Branch>;
export type Container = Sent<compose.Container>;
export type ServiceView = Sent<server.ServiceView>;
export type StackCheckout = Sent<server.StackCheckout>;
export type WorktreeStatus = Sent<overlay.RepoStatus>;
export type WorktreeRemoval = Sent<workspace.Removal>;
export type Overlay = Sent<server.OverlayView>;
export type OverlayPreview = Sent<overlay.Preview>;
export type OrphanOverlay = Sent<overlay.Orphan>;
export type JobInfo = Sent<jobs.Info>;
export type JobStatus = JobInfo["status"];

export { RemovalMode } from "../../bindings/github.com/literallyJoel/stack-orchestrator/internal/workspace/models";

const sent = <T>(call: Promise<T>) => call as Promise<Sent<T>>;

export const api = {
  settings: () => sent(Settings.Get()),
  pickFolder: () => sent(Settings.PickFolder()),
  pickComposeFiles: () => sent(Settings.PickComposeFiles()),
  setWorkspaceRoot: (path: string) => Settings.SetWorkspaceRoot(path),
  setTags: (kind: TagKind, stack: string, id: string, tags: string[]) => sent(Settings.SetTags(kind, stack, id, tags)),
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
  updateRepo: (repo: string, stash: boolean) => sent(Workspace.Update(repo, stash)),
  /** Fetches every repo. An automatic fetch skips repos whose last fetch failed recently. */
  fetchAllRepos: (auto: boolean) => sent(Workspace.FetchAll(auto)),
  checkpointRepo: (repo: string) => sent(Workspace.Checkpoint(repo)),
  previewWorktreeRemoval: (repo: string, path: string) => sent(Workspace.PreviewWorktreeRemoval(repo, path)),
  removeWorktreeWithMode: (repo: string, path: string, mode: workspace.RemovalMode, reviewId: string) =>
    sent(Workspace.RemoveWorktreeWithMode(repo, path, mode, reviewId)),
  openInVSCode: (path: string) => Workspace.OpenInVSCode(path),

  stackStatus: (id: string) => sent(Stacks.Status(id)),
  stackServices: (id: string) => sent(Stacks.Services(id)),
  stackCheckouts: (id: string) => sent(Stacks.Checkouts(id)),
  setStackProfiles: (id: string, profiles: string[]) => Stacks.SetProfiles(id, profiles),
  setServiceTags: (id: string, service: string, tags: string[]) => sent(Stacks.SetServiceTags(id, service, tags)),
  serviceRepoStatus: (id: string, service: string) => sent(Stacks.ServiceRepoStatus(id, service)),
  serviceUpdates: (id: string) => sent(Stacks.ServiceUpdates(id)),
  fetchServiceRepos: (id: string, service: string) => sent(Stacks.FetchServiceRepos(id, service)),
  updateServiceRepos: (id: string, service: string, repos: RepoStatus[]) =>
    sent(Stacks.UpdateServiceRepos(id, service, repos)),
  updateAndRestart: (id: string, service: string, repos: RepoStatus[]) =>
    sent(Stacks.UpdateAndRestart(id, service, repos)),
  stackUp: (id: string) => sent(Stacks.Up(id)),
  stackDown: (id: string) => sent(Stacks.Down(id)),
  stackBuild: (id: string) => sent(Stacks.Build(id)),
  stackRestart: (id: string, service: string) => sent(Stacks.Restart(id, service)),
  stackLogs: (id: string, service: string) => sent(Stacks.Logs(id, service)),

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
  previewTeardown: (id: string, repos: string[]) => sent(Overlays.PreviewTeardown(id, repos)),
  teardownOverlayWithMode: (id: string, repos: string[], mode: workspace.RemovalMode, reviewIds: Record<string, string>) =>
    sent(Overlays.TeardownWithMode(id, repos, mode, reviewIds)),

  jobs: () => sent(Jobs.List()),
  jobOutput: (id: string) => sent(Jobs.Output(id)),
  cancelJob: (id: string) => Jobs.Cancel(id),
};

export type ConnectionState = desktop.ConnectionState;

export const connectionApi = {
  state: () => Connection.State(),
  useLocal: () => Connection.UseLocal(),
};
