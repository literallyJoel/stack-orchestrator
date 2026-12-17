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

asAdmin();

vi.mock("@/lib/api", () => ({
  api: { inventory: vi.fn(), updateRepo: vi.fn(), fetchAllRepos: vi.fn() },
}));

const repo = (name: string, behind: number): RepoStatus => ({
  name,
  path: `/work/${name}`,
  branch: "main",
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

  it("lets operators inspect repositories without fetching or changing them", async () => {
    vi.mocked(can).mockImplementation((method) => method === "WorkspaceService.Inventory" || method.startsWith("StackService."));
    vi.mocked(api.inventory).mockResolvedValue([{ ...repo("restricted", 2), changed: 1 }]);
    render(<ReposPanel workspaceRoot="/operator" />);
    expect((await screen.findAllByText("restricted")).length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: /Fetch all|Checkpoint restricted|Update restricted/ })).toBeNull();
    expect(api.fetchAllRepos).not.toHaveBeenCalled();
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
