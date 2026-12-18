// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { api, type RepoStatus } from "@/lib/api";
import { ActionsContext, useActions } from "@/lib/actions";
import { ServerContext } from "@/lib/serverConnection";
import ReposPanel from "./ReposPanel";
import { asAdmin } from "@/test/permissions";
import { can } from "@/lib/host";
import type { RepoItem } from "@/sdk";
import { PlacementsContext, type Placed } from "@/plugins/placements";

asAdmin();

vi.mock("@/lib/api", () => ({
  api: { inventory: vi.fn(), updateRepo: vi.fn(), checkpointRepo: vi.fn(), fetchAllRepos: vi.fn(), editTags: vi.fn() },
}));

// A plugin's components, which the app would import from its chunks.
const components: Record<string, React.ComponentType<{ repo?: RepoItem }>> = {
  Stashes: ({ repo }) => <span>{repo?.name} stashes</span>,
  Board: () => <button type="button">Git board</button>,
};
vi.mock("@/plugins/loader", () => ({ pluginComponent: (p: { component: string }) => components[p.component] }));
const placed = (slot: string, component: string): Placed => ({
  id: component, slot, component, label: component, description: "", order: null, display: "", columns: 0, when: "",
  hosts: null, requires: null, category: "", page: "", icon: "", accent: "", plugin: "git", version: "0.1.0",
});

const repo = (name: string, behind: number): RepoStatus => ({
  name,
  path: `/work/${name}`,
  branch: "main",
  upstream: "origin/main",
  upstreamGone: false,
  ahead: 0,
  behind,
  changed: 0,
  conflicted: 0,
  worktrees: [],
  fetchedAt: 1_000_000_000,
  hasRemote: true,
});

describe("ReposPanel", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.stubGlobal("matchMedia", vi.fn(() => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() })));
    vi.mocked(api.fetchAllRepos).mockResolvedValue({ id: "fetch-1" } as never);
    vi.mocked(api.inventory).mockResolvedValue([]);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("keeps an open tag draft on the same repo when pinning and saves only local changes", async () => {
    const user = userEvent.setup();
    vi.mocked(api.inventory).mockResolvedValue([repo("api", 0), repo("web", 0)]);
    vi.mocked(api.editTags).mockResolvedValue({ api: ["Backend", "Shared", "QA/Test"], web: ["Frontend"] });
    const panel = (tags: string[]) => <ReposPanel itemTags={{ api: tags, web: ["Frontend"] }} />;
    const { rerender } = render(panel(["Backend", "Old"]));

    await user.click(await screen.findByRole("button", { name: "Edit tags" }));
    await user.click(screen.getByRole("button", { name: "Remove tag Old from api" }));
    await user.type(screen.getByLabelText("Tag for api"), "QA/Test{Escape}");
    await user.click(screen.getByRole("button", { name: "Pin Frontend" }));
    rerender(panel(["Backend", "Old", "Shared"]));
    expect(screen.getByRole("button", { name: "Remove tag Shared from api" })).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Save tags" }));
    expect(api.editTags).toHaveBeenCalledWith("repos", "", "api", { add: ["QA/Test"], remove: ["Old"] });
  });

  it("lets operators inspect repositories without fetching or changing them", async () => {
    vi.mocked(can).mockImplementation((method) => method === "WorkspaceService.Inventory" || method.startsWith("StackService."));
    vi.mocked(api.inventory).mockResolvedValue([{ ...repo("restricted", 2), changed: 1 }]);
    render(<ReposPanel workspaceRoot="/operator" />);
    expect((await screen.findAllByText("restricted")).length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: /Fetch all|Checkpoint restricted|Update restricted/ })).toBeNull();
    expect(api.fetchAllRepos).not.toHaveBeenCalled();
  });

  it("keeps an inline draft through group changes and only restores it for its original repo", async () => {
    const user = userEvent.setup();
    vi.mocked(api.inventory).mockResolvedValue([repo("docs", 0), repo("app", 0)]);
    render(<ReposPanel itemTags={{ docs: ["Guides", "Manual"], app: ["Web"] }} />);
    await user.click(await screen.findByRole("button", { name: "Edit tags" }));
    await user.type(screen.getByLabelText("Tag for docs"), "Review{Enter}Draft{Escape}");
    await user.click(screen.getByRole("button", { name: "Guides" }));
    expect(screen.getByDisplayValue("Draft")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Manual" }));
    expect(screen.queryByDisplayValue("Draft")).toBeNull();
    await user.type(screen.getByRole("searchbox"), "docs");
    expect(screen.getByDisplayValue("docs")).toBe(document.activeElement);
    expect(screen.getByRole("button", { name: "Remove tag Review from docs" })).toBeTruthy();
    expect(screen.getByDisplayValue("Draft")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    await user.click(screen.getByRole("button", { name: "Edit tags" }));
    expect(screen.queryByDisplayValue("Draft")).toBeNull();
  });

  it("offers Update only for repos behind upstream, and shows progress in place", async () => {
    const user = userEvent.setup();
    vi.mocked(api.inventory).mockResolvedValue([repo("accounts", 2), repo("api", 0)]);
    vi.mocked(api.updateRepo).mockResolvedValue({ id: "job-1" } as never);
    render(<ReposPanel />);

    const updates = await screen.findAllByRole("button", { name: "Update accounts" });
    expect(updates).toHaveLength(1);
    await user.click(updates[0]);
    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Update" }));

    await waitFor(() => expect(api.updateRepo).toHaveBeenCalledWith("accounts", false));
    expect(await screen.findByText("Updating…")).toBeTruthy();
  });

  it("keeps an in-progress checkpoint and a stash update mutually exclusive", async () => {
    const user = userEvent.setup();
    vi.mocked(api.inventory).mockResolvedValue([{ ...repo("invoices", 1), changed: 2 }]);
    vi.mocked(api.checkpointRepo).mockResolvedValue({ id: "checkpoint" } as never);
    render(<ReposPanel />);
    const action = { name: "Stash & update invoices" };
    expect(await screen.findByRole("button", action)).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Checkpoint invoices" }));
    expect(api.checkpointRepo).toHaveBeenCalledWith("invoices");
    expect(await screen.findByText("Checkpointing…")).toBeTruthy();
    expect(screen.queryByRole("button", action)).toBeNull();
  });

  it("links each overlay to its card by ID", async () => {
    const user = userEvent.setup();
    const openOverlay = vi.fn();
    const accounts = repo("accounts", 0);
    accounts.worktrees = ["a", "b", "c"].map((o) => ({
      path: `/work/.worktrees/${o}/accounts`,
      branch: "feature/x",
      missing: false,
      main: false,
      overlay: o,
    }));
    vi.mocked(api.inventory).mockResolvedValue([accounts]);
    function WithNavigation() {
      const actions = useActions();
      return (
        <ActionsContext.Provider value={{ ...actions, openOverlay }}>
          <ReposPanel />
        </ActionsContext.Provider>
      );
    }
    render(<WithNavigation />);

    const link = await screen.findByRole("link", { name: "Overlay a" });
    expect(link.getAttribute("href")).toBe("#overlay-a");
    expect(screen.getByRole("link", { name: "Overlay b" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Overlay c" })).toBeTruthy();
    await user.click(link);
    expect(openOverlay).toHaveBeenCalledWith("a");
    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
  });

  it("filters to repos behind upstream and lists them first", async () => {
    const user = userEvent.setup();
    vi.mocked(api.inventory).mockResolvedValue([repo("api", 0), repo("accounts", 2)]);
    render(<ReposPanel />);

    expect(await screen.findByRole("button", { name: /^api main/ })).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Show behind" }));
    expect(screen.queryByRole("button", { name: /^api main/ })).toBeNull();
    expect(screen.getByRole("button", { name: /^accounts main/ })).toBeTruthy();
  });

  it("draws plugins' actions in the header and their badges on every repo", async () => {
    vi.mocked(api.inventory).mockResolvedValue([repo("api", 0), repo("web", 1)]);
    render(
      <PlacementsContext.Provider value={[placed("repos.actions", "Board"), placed("repo.badges", "Stashes")]}>
        <ReposPanel />
      </PlacementsContext.Provider>,
    );
    const header = (await screen.findByRole("heading", { name: "Repos" })).closest("header") as HTMLElement;
    expect(within(header).getByRole("button", { name: "Git board" })).toBeTruthy();
    expect(await screen.findByRole("button", { name: /^api main api stashes/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: /^web main web stashes/ })).toBeTruthy();
  });

  it("waits for a fetchable repo without using up the automatic fetch window", async () => {
    const user = userEvent.setup();
    vi.mocked(api.inventory).mockResolvedValue([{ ...repo("local", 0), hasRemote: false, upstream: "" }]);
    render(<ReposPanel workspaceRoot="/local" />);
    await screen.findByRole("button", { name: /^local main/ });
    expect(screen.queryByRole("button", { name: "Fetch all" })).toBeNull();
    expect(api.fetchAllRepos).not.toHaveBeenCalled();

    vi.mocked(api.inventory).mockResolvedValue([repo("local", 0)]);
    await user.click(screen.getByRole("button", { name: "Refresh" }));
    await waitFor(() => expect(api.fetchAllRepos).toHaveBeenCalledWith(true));
  });

  it("includes unresolved merges in Problems and offers only possible actions in both views", async () => {
    const user = userEvent.setup();
    vi.mocked(api.inventory).mockResolvedValue([
      { ...repo("orders", 1), conflicted: 1, changed: 1 },
      { ...repo("sales", 1), ahead: 1 },
      { ...repo("archive", 0), upstreamGone: true },
      repo("clean", 0),
    ]);
    render(<ReposPanel workspaceRoot="/problems" />);
    await user.click(await screen.findByRole("button", { name: "Show problems" }));
    await user.click(screen.getByRole("button", { name: /^orders main/ }));
    expect(screen.queryByRole("button", { name: /Checkpoint orders|update orders/i })).toBeNull();
    await user.click(screen.getByRole("button", { name: "Table view" }));
    expect(screen.getByText("1 conflict")).toBeTruthy();
    expect(screen.getByText("Diverged")).toBeTruthy();
    expect(screen.getByText("Upstream gone")).toBeTruthy();
    expect(screen.queryByText("clean")).toBeNull();
    expect(screen.queryByRole("button", { name: /Checkpoint orders|update orders|update sales/i })).toBeNull();
  });

  it("fetches every repo when the tab opens, but not again straight away", async () => {
    vi.mocked(api.inventory).mockResolvedValue([repo("sample", 0)]);
    const first = render(<ReposPanel workspaceRoot="/first" />);
    await waitFor(() => expect(api.fetchAllRepos).toHaveBeenCalledTimes(1));
    first.unmount();
    const second = render(<ReposPanel workspaceRoot="/first" />);
    await screen.findByRole("button", { name: /^sample main/ });
    expect(api.fetchAllRepos).toHaveBeenCalledTimes(1);
    second.unmount();
    const third = render(<ReposPanel workspaceRoot="/another" />);
    await waitFor(() => expect(api.fetchAllRepos).toHaveBeenCalledTimes(2));
    third.unmount();
    const ci = { target: { id: "ci", transport: "ssh", settings: { host: "ci" } }, label: "ci", local: false, status: "connected" };
    render(<ServerContext.Provider value={ci}>
      <ReposPanel workspaceRoot="/first" />
    </ServerContext.Provider>);
    await waitFor(() => expect(api.fetchAllRepos).toHaveBeenCalledTimes(3));
  });
});
