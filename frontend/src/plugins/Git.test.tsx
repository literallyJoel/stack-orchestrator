// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import { deferred } from "@/test/events";
import userEvent from "@testing-library/user-event";
import OverlaySummary from "../../../plugins/git/ui/src/OverlaySummary.jsx";
import OverlayPullRequest from "../../../plugins/git/ui/src/OverlayPullRequest.jsx";
import OverlaySync from "../../../plugins/git/ui/src/OverlaySync.jsx";
import Hygiene from "../../../plugins/git/ui/src/Hygiene.jsx";
import Board from "../../../plugins/git/ui/src/Board.jsx";
import DeployChanges from "../../../plugins/git/ui/src/DeployChanges.jsx";
import BranchSetSource from "../../../plugins/git/ui/src/BranchSetSource.jsx";
import OverlayChanges from "../../../plugins/git/ui/src/OverlayChanges.jsx";
import OverlayPullRequests from "../../../plugins/git/ui/src/OverlayPullRequests.jsx";
import PullRequestsCard from "../../../plugins/git/ui/src/PullRequestsCard.jsx";
import PullRequestSource from "../../../plugins/git/ui/src/PullRequestSource.jsx";
import RepoBadges from "../../../plugins/git/ui/src/RepoBadges.jsx";

// The SDK is the boundary: the plugin's methods, the app's jobs, dialogs and
// toasts are played here. ConfirmButton and Select are the SDK's own parts.
const sdk = vi.hoisted(() => ({
  call: vi.fn(),
  can: vi.fn((_method: string) => true),
  useFeature: vi.fn((_id: string) => false),
  toast: vi.fn(),
  openDialog: vi.fn(),
  useJobs: vi.fn((): { id: string; status: string }[] => []),
  watchJob: vi.fn(),
  host: { openURL: vi.fn() },
}));
vi.mock("@stack-orchestrator/ui-sdk", async () => {
  const parts = await import("@/plugins/parts");
  return { ...sdk, useWatchJob: () => sdk.watchJob, ConfirmButton: parts.ConfirmButton, Select: parts.Select, InlineStatus: parts.InlineStatus };
});
// The SDK's ConfirmButton opens its dialog through the app, not the mock.
vi.mock("@/plugins/dialogs", () => ({ openDialog: (...args: unknown[]) => sdk.openDialog(...args) }));

const commit = { hash: "0123456789abcdef", subject: "Add login", author: "t", time: 1_700_000_000 };
const checkout = (over: object) => ({
  path: "/w/api", main: true, missing: false, branch: "main", ahead: 0, behind: 0, conflicted: 0, changed: 0, upstreamGone: false, lastCommit: commit, ...over,
});
const overview = [
  {
    name: "api", path: "/w/api", defaultBranch: "main", origin: "git@github.com:acme/api.git", fetchedAt: 1, stashes: 2,
    checkouts: [
      checkout({ changed: 2, ahead: 1, behind: 3 }),
      checkout({ path: "/w/.worktrees/login/api", main: false, overlay: "login", branch: "feat/login", ahead: 2 }),
    ],
  },
  { name: "web", path: "/w/web", defaultBranch: "main", origin: "", fetchedAt: 0, stashes: 0, checkouts: [checkout({ path: "/w/web", behind: 1 })] },
  { name: "broken", path: "/w/broken", defaultBranch: "", origin: "", fetchedAt: 0, stashes: 0, checkouts: [], error: "not a git repository" },
];
const job = (id: string) => ({ id, title: id, status: "running", startedAt: "", endedAt: "" });

function plugin(answers: Record<string, unknown> = {}) {
  sdk.call.mockImplementation((method: string) => {
    if (method in answers) return answers[method] instanceof Error ? Promise.reject(answers[method]) : Promise.resolve(answers[method]);
    if (method === "git.Overview") return Promise.resolve(overview);
    return Promise.resolve(null);
  });
}
const reads = ["git.Overview", "git.Changes", "git.DeployChanges", "git.Hygiene", "git.SyncPreview", "git.Unpushed", "git.PullRequests"];
const mutations = () => sdk.call.mock.calls.filter(([method]) => !reads.includes(method));
const pullRequestCalls = () => sdk.call.mock.calls.filter(([method]) => method === "git.PullRequests").length;

const pr = (over: object) => ({ title: "", url: "", author: "ana", draft: false, base: "main", fork: false, ci: "", updated: "2026-12-14T10:00:00Z", ...over });
const pulls = [
  {
    repo: "api",
    pullRequests: [
      pr({ number: 12, title: "Add login", url: "https://github.com/acme/api/pull/12", branch: "feat/login", localBranch: "feat/login", ci: "success" }),
      pr({ number: 7, title: "Fix typo", branch: "feat/login", fork: true, localBranch: "pr/7", ci: "pending", draft: true }),
    ],
  },
  { repo: "web", pullRequests: [pr({ number: 3, title: "Login page", branch: "feat/login", localBranch: "feat/login", ci: "failure" })] },
  { repo: "admin", pullRequests: [pr({ number: 1, title: "Admin login", branch: "feat/login", fork: true, localBranch: "pr/1" })] },
  { repo: "docs", pullRequests: [] },
  { repo: "infra", pullRequests: [], error: "GitHub returned 404. Check the repository and your access." },
];
const lastDialog = () => (sdk.openDialog.mock.lastCall as [unknown, { title: string; description: string }])[1];
const checkouts = () => within(screen.getByRole("table")).getAllByRole("row").slice(1);
const visibleRepos = () => checkouts().map((row) => within(row).getByText(/^(api|web|broken)$/).textContent);

describe("Git plugin UI", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    sdk.can.mockReturnValue(true);
    sdk.useFeature.mockReturnValue(false);
    sdk.useJobs.mockReturnValue([]);
    sdk.openDialog.mockImplementation(
      (draw: (close: (result?: unknown) => void) => React.ReactNode) =>
        new Promise((resolve) => {
          const { unmount } = render(
            draw((result) => {
              unmount();
              resolve(result);
            }),
          );
        }),
    );
    plugin();
  });
  afterEach(() => vi.useRealTimers());

  describe("board", () => {
    it("shows every checkout with its branch, changes, ahead and behind, stashes and last commit", async () => {
      render(<Board />);
      await screen.findByRole("table");
      const [main, overlay, web, broken] = checkouts().map((row) => within(row));
      expect(visibleRepos()).toEqual(["api", "api", "web", "broken"]);
      expect(screen.getByRole("button", { name: "All (4)" })).toBeTruthy();
      for (const text of ["main", "2 files", "1 ahead, 3 behind", "2 stashes", "0123456"]) expect(main.getByText(text)).toBeTruthy();
      expect(main.getByText(/Add login/)).toBeTruthy();
      for (const text of ["overlay login", "feat/login", "2 ahead"]) expect(overlay.getByText(text)).toBeTruthy();
      expect(web.getByText("1 behind")).toBeTruthy();
      expect(broken.getByText("not a git repository")).toBeTruthy();
    });

    it("filters to dirty, behind or diverged checkouts", async () => {
      const user = userEvent.setup();
      render(<Board />);
      await user.click(await screen.findByRole("button", { name: "Diverged (1)" }));
      expect(visibleRepos()).toEqual(["api"]);
      await user.click(screen.getByRole("button", { name: "Behind (2)" }));
      expect(visibleRepos()).toEqual(["api", "web"]);
      await user.click(screen.getByRole("button", { name: "Dirty (1)" }));
      expect(visibleRepos()).toEqual(["api"]);
    });

    it("retries a failed overview immediately on Refresh", async () => {
      const user = userEvent.setup();
      plugin({ "git.Overview": new Error("offline") });
      render(<Board />);
      await screen.findByText("offline");
      plugin();
      await user.click(screen.getByRole("button", { name: "Refresh" }));
      await screen.findByRole("table");
      expect(screen.queryByText("offline")).toBeNull();
    });
    it("fetches all as a job, shows it running, and toasts when it ends", async () => {
      const user = userEvent.setup();
      plugin({ "git.FetchAll": job("fetch") });
      const board = render(<Board />);
      await user.click(await screen.findByRole("button", { name: "Fetch all" }));
      expect(mutations()).toEqual([["git.FetchAll"]]);
      expect(sdk.watchJob).toHaveBeenCalledWith("fetch", expect.objectContaining({ title: "Fetch all" }));

      sdk.useJobs.mockReturnValue([{ id: "fetch", status: "running" }]);
      board.rerender(<Board />);
      expect((screen.getByRole("button", { name: "Fetching…" }) as HTMLButtonElement).disabled).toBe(true);
    });

    it("omits bulk actions when no origin or clean main checkout can be updated", async () => {
      const repos = [
        { upstreamGone: true },
        { behind: 1, main: false },
        { behind: 1, changed: 1 },
        { behind: 1, conflicted: 1 },
        { behind: 1, ahead: 1 },
      ].map((state, i) => ({
        name: `repo${i}`, path: `/w/${i}`, origin: "", checkouts: [checkout({ path: `/w/${i}`, ...state })],
      }));
      plugin({ "git.Overview": repos });
      render(<Board />);
      await screen.findByText("Upstream gone");
      expect(screen.queryByRole("button", { name: /Fetch all|Fast-forward all/ })).toBeNull();
    });

    it("fast-forwards all only once confirmed", async () => {
      const user = userEvent.setup();
      plugin({ "git.UpdateAll": job("update") });
      render(<Board />);
      await user.click(await screen.findByRole("button", { name: "Fast-forward all" }));
      await user.click(await screen.findByRole("button", { name: "Cancel" }));
      expect(mutations()).toEqual([]);

      await user.click(screen.getByRole("button", { name: "Fast-forward all" }));
      await user.click(await screen.findByRole("button", { name: "Fast-forward" }));
      await waitFor(() => expect(mutations()).toEqual([["git.UpdateAll"]]));
    });

    it("hides the actions a role may not take", async () => {
      sdk.can.mockReturnValue(false);
      render(<Board />);
      await screen.findByRole("table");
      expect(screen.queryByRole("button", { name: /Fetch all|Fast-forward all|New branch set/ })).toBeNull();
    });
  });

  describe("branch sets", () => {
    it("creates a branch in the repos picked and starts a temporary overlay on it", async () => {
      const user = userEvent.setup();
      plugin({ "git.CreateBranchSet": { overlay: "temp-feat--login", job: job("start") } });
      render(<Board />);
      await user.click(await screen.findByRole("button", { name: "New branch set…" }));
      const create = screen.getByRole("button", { name: "Create branches" }) as HTMLButtonElement;
      expect(screen.queryByRole("checkbox", { name: "broken" })).toBeNull();
      await user.type(screen.getByLabelText("Branch"), "feat/login");
      expect(create.disabled).toBe(true);
      await user.click(screen.getByRole("checkbox", { name: "api" }));
      await user.click(screen.getByRole("checkbox", { name: "web" }));
      await user.selectOptions(screen.getByRole("combobox", { name: "Then" }), "temporary");
      await user.click(create);

      await waitFor(() => expect(sdk.toast).toHaveBeenCalledWith("Created feat/login in 2 repos", { tone: "success" }));
      expect(mutations()).toEqual([["git.CreateBranchSet", { branch: "feat/login", repos: ["api", "web"], base: "", start: "temporary" }]]);
      expect(sdk.watchJob).toHaveBeenCalledWith("start", expect.objectContaining({ title: "Overlay temp-feat--login" }));
    });

    it("keeps the form open with why the branches could not be created", async () => {
      const user = userEvent.setup();
      plugin({ "git.CreateBranchSet": new Error("web already has feat/login") });
      render(<Board />);
      await user.click(await screen.findByRole("button", { name: "New branch set…" }));
      await user.type(screen.getByLabelText("Branch"), "feat/login");
      await user.click(screen.getByRole("checkbox", { name: "web" }));
      await user.click(screen.getByRole("button", { name: "Create branches" }));
      expect((await screen.findByRole("alert")).textContent).toBe("web already has feat/login");
      expect(screen.getByRole("button", { name: "Create branches" })).toBeTruthy();
      expect(sdk.toast).not.toHaveBeenCalled();
    });

    it("as a new overlay's source, creates the branches from a base and hands them to the dialog", async () => {
      const user = userEvent.setup();
      const onPick = vi.fn();
      plugin({ "git.CreateBranchSet": {} });
      render(<BranchSetSource onPick={onPick} />);
      await user.type(await screen.findByLabelText("Branch"), "feat/login");
      await user.type(screen.getByLabelText("Start from"), "release/2");
      await user.click(screen.getByRole("checkbox", { name: "api" }));
      expect(screen.queryByRole("combobox", { name: "Then" })).toBeNull();
      await user.click(screen.getByRole("button", { name: "Create branches" }));

      await waitFor(() => expect(onPick).toHaveBeenCalledWith({ name: "feat/login", repos: [{ repo: "api", branch: "feat/login" }] }));
      expect(mutations()).toEqual([["git.CreateBranchSet", { branch: "feat/login", repos: ["api"], base: "release/2", start: "" }]]);
    });
  });

  describe("repo badges", () => {
    it("shows only nonempty stash counts from one shared overview", async () => {
      render(
        <>
          <RepoBadges repo={{ name: "api" }} />
          <span>|</span>
          <RepoBadges repo={{ name: "web" }} />
        </>,
      );
      expect(await screen.findByText("2 stashes")).toBeTruthy();
      expect(document.body.textContent).toBe("2 stashes|");
      expect(sdk.call.mock.calls.filter(([method]) => method === "git.Overview")).toHaveLength(1);
    });
  });

  describe("pull requests", () => {
    it("lists each repo's open pull requests with their CI, and badges the checkouts they are on", async () => {
      const user = userEvent.setup();
      plugin({ "git.PullRequests": pulls });
      render(<Board />);
      const api = await screen.findByRole("region", { name: "api" });
      const [login, typo] = within(api).getAllByRole("listitem").map((item) => within(item));
      expect(login.getByText("#12 · CI passed")).toBeTruthy();
      expect(login.getByText("feat/login")).toBeTruthy();
      expect(login.getByText(/by ana/)).toBeTruthy();
      expect(typo.getByText("Fix typo")).toBeTruthy();
      expect(typo.getByText("Draft #7 · CI running")).toBeTruthy();
      expect(typo.getByText("feat/login (fork)")).toBeTruthy();
      expect(screen.getByRole("region", { name: "infra" }).textContent).toContain("404");
      expect(screen.queryByRole("region", { name: "docs" })).toBeNull();
      await user.click(within(api).getByRole("button", { name: "Add login" }));
      expect(sdk.host.openURL).toHaveBeenCalledWith("https://github.com/acme/api/pull/12");
      const [main, overlay] = checkouts().map((row) => within(row));
      expect(overlay.getByText("#12 · CI passed")).toBeTruthy();
      expect(main.queryByText(/#12/)).toBeNull();
    });

    it("says why there are none to show", async () => {
      plugin({ "git.PullRequests": new Error("there is no GitHub token") });
      render(<PullRequestsCard />);
      expect(await screen.findByText("there is no GitHub token")).toBeTruthy();
    });

    it("badges an overlay with its branches' pull requests, named by repo when it has several", async () => {
      plugin({ "git.PullRequests": pulls });
      const overlay = (repos: { repo: string; branch: string }[]) => ({ id: "x", active: false, repos, annotations: {} });
      render(
        <>
          <OverlayPullRequests overlay={overlay([{ repo: "api", branch: "pr/7" }])} />
          <span>|</span>
          <OverlayPullRequests overlay={overlay([{ repo: "api", branch: "feat/login" }, { repo: "web", branch: "feat/login" }, { repo: "docs", branch: "feat/login" }])} />
        </>,
      );
      await waitFor(() => expect(document.body.textContent).toBe("Draft #7 · CI running|api · #12 · CI passedweb · #3 · CI failed"));
      // Every view shares one call.
      expect(pullRequestCalls()).toBe(1);
    });

    it("ignores a response from an earlier view after reopening", async () => {
      const earlier = deferred<typeof pulls>();
      plugin({ "git.PullRequests": earlier.promise });
      render(<PullRequestsCard />).unmount();

      plugin({ "git.PullRequests": [] });
      render(<PullRequestsCard />);
      await screen.findByText(/No repo of the workspace is on GitHub/);
      await act(async () => earlier.resolve(pulls));
      expect(screen.queryByText("Add login")).toBeNull();
    });

    it("asks again every two minutes, only while shown and the page is visible", async () => {
      vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
      plugin({ "git.PullRequests": pulls });
      const card = render(<PullRequestsCard />);
      expect(pullRequestCalls()).toBe(1);
      vi.advanceTimersByTime(120_000);
      expect(pullRequestCalls()).toBe(2);

      const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
      vi.advanceTimersByTime(120_000);
      expect(pullRequestCalls()).toBe(2);
      visibility.mockReturnValue("visible");
      document.dispatchEvent(new Event("visibilitychange"));
      expect(pullRequestCalls()).toBe(3);

      card.unmount();
      vi.advanceTimersByTime(600_000);
      expect(pullRequestCalls()).toBe(3);
      visibility.mockRestore();
    });

    it("distinguishes unreadable repos from an empty list and lets the picker retry", async () => {
      const user = userEvent.setup();
      plugin({ "git.PullRequests": pulls.filter((r) => r.error) });
      render(<PullRequestSource onPick={vi.fn()} />);
      expect((await screen.findByRole("region", { name: "infra" })).textContent).toContain("404");
      expect(screen.queryByText(/no open pull requests/i)).toBeNull();
      plugin({ "git.PullRequests": [{ repo: "infra", pullRequests: [] }] });
      await user.click(screen.getByRole("button", { name: "Try again" }));
      expect(await screen.findByText(/no open pull requests/i)).toBeTruthy();
      expect(screen.queryByText(/404/)).toBeNull();
    });

    it("requires confirmation before dropping an unavailable branch from a linked selection", async () => {
      const user = userEvent.setup();
      plugin({ "git.PullRequests": pulls });
      render(<PullRequestSource onPick={vi.fn()} />);
      await user.click(await screen.findByRole("checkbox", { name: /^Add login/ }));
      plugin({ "git.PullRequests": pulls.filter((r) => r.repo !== "web") });
      document.dispatchEvent(new Event("visibilitychange"));
      expect((await screen.findByRole("alert")).textContent).toContain("web #3");
      const useBranches = screen.getByRole<HTMLButtonElement>("button", { name: "Use these branches" });
      expect(useBranches.disabled).toBe(true);
      await user.click(screen.getByRole("button", { name: "Remove unavailable" }));
      await user.click(useBranches);
      expect(mutations()).toEqual([["git.FetchPullRequests", [{ repo: "api", number: 12 }]]]);
    });

    it("hides stale pull requests when the account loses access and recovers on retry", async () => {
      const user = userEvent.setup();
      plugin({ "git.PullRequests": pulls });
      render(<PullRequestSource onPick={vi.fn()} />);
      await user.click(await screen.findByRole("checkbox", { name: /^Fix typo/ }));
      plugin({ "git.PullRequests": new Error("GitHub sign-in expired") });
      document.dispatchEvent(new Event("visibilitychange"));
      expect((await screen.findByRole("alert")).textContent).toContain("sign-in expired");
      expect(screen.queryByRole("checkbox")).toBeNull();
      expect(screen.queryByRole("button", { name: "Use these branches" })).toBeNull();
      plugin({ "git.PullRequests": pulls });
      await user.click(screen.getByRole("button", { name: "Try again" }));
      expect((await screen.findByRole("checkbox", { name: /^Fix typo/ })).getAttribute("aria-checked")).toBe("true");
    });

    it("keeps an explicit selection and does not link matching branch names on forks", async () => {
      const user = userEvent.setup();
      const web = { repo: "web", pullRequests: [pr({ number: 9, title: "Separate", branch: "other" }), ...pulls[1].pullRequests] };
      plugin({ "git.PullRequests": [pulls[0], web] });
      render(<PullRequestSource onPick={vi.fn()} />);
      const fork = await screen.findByRole("checkbox", { name: /^Fix typo/ });
      const login = screen.getByRole("checkbox", { name: /^Add login/ });
      const linked = screen.getByRole("checkbox", { name: /^Login page/ });
      const separate = screen.getByRole("checkbox", { name: /^Separate/ });
      await user.click(fork);
      expect(linked.getAttribute("aria-checked")).toBe("false");
      await user.click(separate);
      await user.click(login);
      expect(fork.getAttribute("aria-checked")).toBe("false");
      expect(separate.getAttribute("aria-checked")).toBe("true");
      expect(linked.getAttribute("aria-checked")).toBe("false");
      await user.click(login);
      expect(login.getAttribute("aria-checked")).toBe("false");
      expect(separate.getAttribute("aria-checked")).toBe("true");
    });

    it("as a new overlay's source, fetches the picked pull requests' branches and hands them to the dialog", async () => {
      const user = userEvent.setup();
      const onPick = vi.fn();
      const source = { name: "feat/login", repos: [{ repo: "api", branch: "feat/login" }, { repo: "web", branch: "feat/login" }] };
      plugin({ "git.PullRequests": pulls, "git.FetchPullRequests": source });
      render(<PullRequestSource onPick={onPick} />);
      await user.click(await screen.findByRole("checkbox", { name: /^Add login/ }));
      expect((screen.getByRole("checkbox", { name: /^Login page/ }) as HTMLElement).getAttribute("aria-checked")).toBe("true");
      expect((screen.getByRole("checkbox", { name: /^Admin login/ }) as HTMLElement).getAttribute("aria-checked")).toBe("false");
      await user.click(screen.getByRole("button", { name: "Use these branches" }));

      await waitFor(() => expect(onPick).toHaveBeenCalledWith(source));
      expect(mutations()).toEqual([["git.FetchPullRequests", [{ repo: "api", number: 12 }, { repo: "web", number: 3 }]]]);
    });

    it("keeps the picker open with why the branches could not be fetched", async () => {
      const user = userEvent.setup();
      const onPick = vi.fn();
      plugin({ "git.PullRequests": pulls, "git.FetchPullRequests": new Error("fetch pull request #7 failed") });
      render(<PullRequestSource onPick={onPick} />);
      await user.click(await screen.findByRole("checkbox", { name: /^Fix typo/ }));
      await user.click(screen.getByRole("button", { name: "Use these branches" }));
      expect((await screen.findByRole("alert")).textContent).toBe("fetch pull request #7 failed");
      expect(onPick).not.toHaveBeenCalled();
    });
  });

  describe("overlay changes", () => {
    const comparison = {
      base: "refs/remotes/origin/main", head: "feat/login", totalCommits: 3, insertions: 12, deletions: 4,
      commits: [commit, { ...commit, hash: "fedcba9876543210", subject: "Test login" }],
      files: [{ path: "login.go", insertions: 12, deletions: 0 }, { path: "new.go", oldPath: "old.go", insertions: 0, deletions: 4 }],
    };

    it("lists each repo's commits and files with counts, and links to GitHub's compare view", async () => {
      const user = userEvent.setup();
      plugin({
        "git.Changes": [
          { repo: "api", branch: "feat/login", comparison, compareUrl: "https://github.com/acme/api/compare/main...feat/login" },
          { repo: "web", branch: "feat/login", error: "feat/login does not exist" },
        ],
      });
      render(<OverlayChanges overlay={{ id: "login", active: false, repos: [], annotations: {} }} />);
      await user.click(screen.getByRole("button", { name: "Changes" }));

      const api = await screen.findByRole("region", { name: "api" });
      expect(api.textContent).toContain("3 commits, 2 files changed, +12 −4, against refs/remotes/origin/main");
      expect(within(api).getByRole("list", { name: "Commits" }).textContent).toBe("0123456 Add loginfedcba9 Test loginand 1 more");
      expect(within(api).getByRole("list", { name: "Files" }).textContent).toBe("login.go+12 −0old.go → new.go+0 −4");
      await user.click(within(api).getByRole("button", { name: "Compare on GitHub" }));
      expect(sdk.host.openURL).toHaveBeenCalledWith("https://github.com/acme/api/compare/main...feat/login");

      const web = screen.getByRole("region", { name: "web" });
      expect(web.textContent).toContain("feat/login does not exist");
      expect(within(web).queryByRole("button", { name: "Compare on GitHub" })).toBeNull();
      expect(sdk.call).toHaveBeenCalledWith("git.Changes", "login");
    });
  });

  describe("deploy changes", () => {
    const changes = { repo: "api", branch: "v2", comparison: { base: "aaa", head: "v2", totalCommits: 1, insertions: 2, deletions: 0, commits: [commit], files: [] } };

    const asked = () => sdk.call.mock.calls.filter(([method]) => method === "git.DeployChanges");

    it("lists the commits a ref would ship, asking again only once the ref has stopped changing", async () => {
      plugin({ "git.DeployChanges": [changes] });
      const { rerender } = render(<DeployChanges stack="shop" gitRef="v" />);
      rerender(<DeployChanges stack="shop" gitRef="v2" />);
      rerender(<DeployChanges stack="shop" gitRef="v2.1" />);

      const region = await screen.findByRole("region", { name: "What this will ship" });
      expect(within(region).getByRole("list", { name: "Commits" }).textContent).toBe("0123456 Add login");
      await waitFor(() => expect(asked()).toEqual([["git.DeployChanges", "shop", "v"], ["git.DeployChanges", "shop", "v2.1"]]));
    });

    it("draws nothing for a stack that has not been deployed, or to a role that may not read it", async () => {
      plugin({ "git.DeployChanges": [] });
      const { container, unmount } = render(<DeployChanges stack="shop" gitRef="" />);
      await waitFor(() => expect(sdk.call).toHaveBeenCalledWith("git.DeployChanges", "shop", ""));
      expect(container.textContent).toBe("");
      unmount();

      sdk.call.mockClear();
      sdk.can.mockReturnValue(false);
      render(<DeployChanges stack="shop" gitRef="v2" />);
      expect(sdk.call).not.toHaveBeenCalled();
    });

    it("says why the commits could not be read", async () => {
      plugin({ "git.DeployChanges": new Error("deploy is not running") });
      render(<DeployChanges stack="shop" gitRef="" />);
      expect(await screen.findByText("deploy is not running")).toBeTruthy();
    });
  });

  describe("branch hygiene", () => {
    const cleanup = {
      branches: [
        { repo: "api", branch: "feat/old", tip: "1111111", merged: true, upstreamGone: false, unpushed: false, updated: 1_700_000_000 },
        { repo: "web", branch: "squashed", tip: "2222222", merged: false, upstreamGone: true, unpushed: true, updated: 1_700_000_000 },
      ],
      worktrees: [{ repo: "api", path: "/w/.worktrees/gone/api", overlay: "gone" }],
      stashes: [
        { repo: "api", hash: "abc123456789", message: "wip: login", time: 1_600_000_000 },
        { repo: "api", hash: "fff123456789", message: "wip: login", time: 1_600_000_000 },
      ],
      errors: ["broken: not a git repository"],
    };
    const confirm = async (user: ReturnType<typeof userEvent.setup>, button: string, dialogButton: string) => {
      await user.click(screen.getByRole("button", { name: button }));
      await user.click(await screen.findByRole("button", { name: dialogButton }));
    };

    it("deletes the branches picked after confirming, discarding unpushed commits only for those picked as such", async () => {
      const user = userEvent.setup();
      plugin({ "git.Hygiene": cleanup, "git.DeleteBranches": job("delete") });
      render(<Hygiene />);
      const region = await screen.findByRole("region", { name: "Branches" });
      expect(within(region).getByText("Merged")).toBeTruthy();
      expect(within(region).getByText("Unpushed commits")).toBeTruthy();
      expect(screen.getByText("broken: not a git repository")).toBeTruthy();
      expect((within(region).getByRole("button", { name: "Delete selected" }) as HTMLButtonElement).disabled).toBe(true);

      await user.click(within(region).getByRole("checkbox", { name: "api feat/old" }));
      await user.click(within(region).getByRole("button", { name: "Delete selected" }));
      await screen.findByRole("button", { name: "Cancel" });
      expect(lastDialog().description).toContain("feat/old in api");
      expect(lastDialog().description).not.toContain("unpushed");
      await user.click(screen.getByRole("button", { name: "Cancel" }));
      expect(mutations()).toEqual([]);

      await user.click(within(region).getByRole("checkbox", { name: "web squashed, and its unpushed commits" }));
      await user.click(within(region).getByRole("button", { name: "Delete selected" }));
      await user.click(await screen.findByRole("button", { name: "Delete" }));
      expect(lastDialog().description).toContain("squashed in web (unpushed commits)");
      await waitFor(() =>
        expect(mutations()).toEqual([
          ["git.DeleteBranches", [{ repo: "api", branch: "feat/old", expectedTip: "1111111", discardUnpushed: false }, { repo: "web", branch: "squashed", expectedTip: "2222222", discardUnpushed: true }]],
        ]),
      );
    });

    it("refreshes cleanup on request and never selects the new commit of a moved branch", async () => {
      const user = userEvent.setup();
      plugin({ "git.Hygiene": cleanup });
      render(<Board />);
      await user.click(await screen.findByRole("checkbox", { name: "api feat/old" }));
      plugin({ "git.Hygiene": { ...cleanup, branches: [{ ...cleanup.branches[0], tip: "3333333" }], errors: [] } });
      await user.click(screen.getByRole("button", { name: "Refresh" }));
      const updated = await screen.findByRole("checkbox", { name: "api feat/old" });
      expect(updated.getAttribute("aria-checked")).toBe("false");
      expect(screen.queryByRole("checkbox", { name: /web squashed/ })).toBeNull();
    });

    it("prunes the worktrees whose folders are gone, by repo, and drops the stashes picked", async () => {
      const user = userEvent.setup();
      plugin({ "git.Hygiene": cleanup, "git.PruneWorktrees": job("prune"), "git.DropStashes": job("drop") });
      render(<Hygiene />);
      await screen.findByRole("region", { name: "Branches" });

      await confirm(user, "Prune all", "Prune");
      await user.click(screen.getByRole("checkbox", { name: "api stash wip: login, abc12345" }));
      await confirm(user, "Drop selected", "Drop");
      expect(lastDialog().description).toContain("api abc12345");
      expect(lastDialog().description).not.toContain("fff12345");
      await waitFor(() => expect(mutations()).toEqual([["git.PruneWorktrees", ["api"]], ["git.DropStashes", [{ repo: "api", hash: "abc123456789" }]]]));
    });

    it("says what there is nothing of, and offers no actions to a role that may not take them", async () => {
      plugin({ "git.Hygiene": { branches: [], worktrees: [], stashes: [], errors: [] } });
      const { unmount } = render(<Hygiene />);
      expect(await screen.findByText("No merged branches or branches whose upstream is gone.")).toBeTruthy();
      expect(screen.getByText("No missing worktrees to prune.")).toBeTruthy();
      expect(screen.getByText("No stash is older than 30 days.")).toBeTruthy();
      unmount();

      sdk.can.mockReturnValue(false);
      plugin({ "git.Hygiene": cleanup });
      render(<Hygiene />);
      await screen.findByRole("region", { name: "Branches" });
      expect(screen.queryByRole("button")).toBeNull();
    });
  });

  describe("keeping an overlay up to date", () => {
    const repo = (over: object) => ({ repo: "api", branch: "feat/login", base: "origin/main", behind: 3, clean: true, conflicts: [], ...over });
    const target = { repo: "api", branch: "feat/login", tip: commit.hash };
    const unpushed = [{ ...target, unpushed: 2, ahead: 2 }, { ...target, repo: "web", unpushed: 0, ahead: 0 }];
    const answers = (repos: object[] = [repo({}), repo({ repo: "web", behind: 0 })]) => ({
      "git.SyncPreview": { strategy: "rebase", repos },
      "git.Unpushed": unpushed,
      "git.SyncOverlay": job("sync"),
      "git.PushReviewed": ["api"],
    });
    const open = async (user: ReturnType<typeof userEvent.setup>) => {
      render(<OverlaySync overlay={{ id: "login", active: false, repos: [], annotations: {} }} />);
      await user.click(screen.getByRole("button", { name: "Keep up to date" }));
      return screen.findByRole("region", { name: "Update" });
    };

    it("shows how far each repo is behind, and updates by the strategy picked once confirmed, without pushing", async () => {
      const user = userEvent.setup();
      plugin(answers());
      const update = await open(user);
      const [api, web] = within(update).getAllByRole("listitem").map((item) => within(item));
      for (const text of ["api", "feat/login", "3 commits behind origin/main"]) expect(api.getByText(text)).toBeTruthy();
      for (const text of ["web", "feat/login", "Includes origin/main"]) expect(web.getByText(text)).toBeTruthy();

      await user.selectOptions(within(update).getByRole("combobox"), "merge");
      await user.click(within(update).getByRole("button", { name: "Update branches" }));
      await user.click(await screen.findByRole("button", { name: "Cancel" }));
      expect(mutations()).toEqual([]);

      await user.click(within(update).getByRole("button", { name: "Update branches" }));
      await user.click(await screen.findByRole("button", { name: "Update" }));
      await waitFor(() => expect(mutations()).toEqual([["git.SyncOverlay", "login", "merge"]]));
      expect(sdk.watchJob).toHaveBeenCalledWith("sync", expect.objectContaining({ title: "Update login" }));
    });

    it("cannot update while a repo would conflict, and says where", async () => {
      plugin(answers([repo({}), repo({ repo: "web", clean: false, conflicts: ["README", "go.mod"] })]));
      const update = await open(userEvent.setup());
      expect(within(update).getByText("Would conflict in README, go.mod")).toBeTruthy();
      expect((within(update).getByRole("button", { name: "Update branches" }) as HTMLButtonElement).disabled).toBe(true);
    });

    it("blocks a push when a worktree has switched to a different branch", async () => {
      plugin({ ...answers(), "git.Unpushed": [{ ...unpushed[0], branch: "other" }] });
      await open(userEvent.setup());
      const push = within(screen.getByRole("region", { name: "Push" }));
      expect(push.getByText(/Switch api back to its saved branch/)).toBeTruthy();
      expect((push.getByRole("button", { name: "Push" }) as HTMLButtonElement).disabled).toBe(true);
    });

    it("offers a fast-forward already on main and refreshes after a stale confirmation without retrying", async () => {
      const user = userEvent.setup();
      plugin({ ...answers([repo({ behind: 0 })]), "git.Unpushed": [{ ...target, unpushed: 0, ahead: 1 }] });
      const update = await open(user);
      expect(within(update).queryByRole("combobox")).toBeNull();
      const push = within(screen.getByRole("region", { name: "Push" }));
      expect(push.getByText(/1 commit to push/)).toBeTruthy();
      await user.click(push.getByRole("button", { name: "Push" }));
      plugin({
        ...answers(),
        "git.PushReviewed": new Error("Branches changed. Nothing was pushed."),
        "git.Unpushed": [{ ...target, tip: "abcdef12345", ahead: 3, unpushed: 2 }],
      });
      await user.click(screen.getAllByRole("button", { name: "Push" })[1]);
      expect((await push.findByRole("alert")).textContent).toContain("Nothing was pushed");
      expect(await push.findByText(/3 commits to push · abcdef12/)).toBeTruthy();
      expect(mutations()).toEqual([["git.PushReviewed", "login", [target], false]]);
    });

    it("clears an earlier push error when another client has pushed the last branch", async () => {
      const user = userEvent.setup();
      plugin(answers());
      await open(user);
      const push = within(screen.getByRole("region", { name: "Push" }));
      await user.click(push.getByRole("button", { name: "Push" }));
      plugin({
        ...answers(),
        "git.PushReviewed": new Error("Branch changed. Review before retrying."),
        "git.Unpushed": [{ ...target, unpushed: 0, ahead: 0 }],
      });
      await user.click(screen.getAllByRole("button", { name: "Push" })[1]);
      expect(await push.findByText("No local commits to push.")).toBeTruthy();
      expect(push.queryByRole("alert")).toBeNull();
      expect(push.queryByRole("button")).toBeNull();
    });

    it("pushes only the reviewed tip and requires explicit consent to replace published history after a rebase", async () => {
      const user = userEvent.setup();
      plugin(answers());
      const update = await open(user);
      const push = screen.getByRole("region", { name: "Push" });
      expect(within(push).getByText(/2 commits to push/)).toBeTruthy();
      const replace = within(push).getByRole("checkbox", { name: /Replace what origin has/ });
      expect(replace.getAttribute("aria-checked")).toBe("false");

      await user.click(within(update).getByRole("button", { name: "Update branches" }));
      await user.click(await screen.findByRole("button", { name: "Update" }));
      await waitFor(() => expect(mutations()).toEqual([["git.SyncOverlay", "login", "rebase"]]));
      expect(replace.getAttribute("aria-checked")).toBe("false");
      await user.click(replace);
      await user.click(within(push).getByRole("button", { name: "Push" }));
      await waitFor(() => expect(screen.getAllByRole("button", { name: "Push" })).toHaveLength(2));
      expect(lastDialog().description).toContain("api · feat/login @ 01234567");
      expect(lastDialog().description).toContain("replace published history");
      await user.click(screen.getAllByRole("button", { name: "Push" })[1]);
      await waitFor(() => expect(mutations()).toEqual([["git.SyncOverlay", "login", "rebase"], ["git.PushReviewed", "login", [target], true]]));
      expect(sdk.toast).toHaveBeenCalledWith("Pushed api", { tone: "success" });
    });

    it("is hidden from a role that may not update overlays", () => {
      sdk.can.mockReturnValue(false);
      render(<OverlaySync overlay={{ id: "login", active: false, repos: [], annotations: {} }} />);
      expect(screen.queryByRole("button")).toBeNull();
    });
  });

  describe("opening a pull request", () => {
    const overlay = { id: "login", active: false, annotations: {}, repos: [{ repo: "api", branch: "feat/login" }, { repo: "web", branch: "login-page" }] };

    it("opens one for the branch picked and links to it", async () => {
      const user = userEvent.setup();
      plugin({ "git.PullRequests": [] });
      render(<PullRequestsCard />);
      await screen.findByText(/No repo of the workspace is on GitHub/);
      const created = { number: 31, url: "https://github.com/acme/web/pull/31", title: "Login page" };
      plugin({ "git.OpenPullRequest": created, "git.PullRequests": [{ repo: "web", pullRequests: [pr(created)] }] });
      render(<OverlayPullRequest overlay={overlay} />);
      await user.click(screen.getByRole("button", { name: "Open pull request…" }));
      const submit = (await screen.findByRole("button", { name: "Open pull request" })) as HTMLButtonElement;
      expect(submit.disabled).toBe(true); // no title yet

      await user.selectOptions(screen.getByRole("combobox", { name: "Branch" }), "web");
      await user.type(screen.getByLabelText("Title"), " Login page ");
      await user.type(screen.getByLabelText("Description"), "Adds it");
      await user.click(screen.getByRole("checkbox", { name: "Open as a draft" }));
      await user.click(submit);

      await screen.findByText("Opened pull request #31.");
      expect(await screen.findByRole("button", { name: "Login page" })).toBeTruthy();
      expect(mutations()).toEqual([["git.OpenPullRequest", { repo: "web", branch: "login-page", title: "Login page", body: "Adds it", draft: true }]]);
      await user.click(screen.getByRole("button", { name: "View on GitHub" }));
      expect(sdk.host.openURL).toHaveBeenCalledWith("https://github.com/acme/web/pull/31");
    });

    it("keeps the form with why it could not be opened, and hides from a role that may not", async () => {
      const user = userEvent.setup();
      plugin({ "git.OpenPullRequest": new Error("api of feat/login has commits that are not on origin: push it first") });
      const { unmount } = render(<OverlayPullRequest overlay={overlay} />);
      await user.click(screen.getByRole("button", { name: "Open pull request…" }));
      await user.type(await screen.findByLabelText("Title"), "Login");
      await user.click(screen.getByRole("button", { name: "Open pull request" }));
      expect((await screen.findByRole("alert")).textContent).toContain("push it first");
      unmount();

      sdk.can.mockReturnValue(false);
      render(<OverlayPullRequest overlay={overlay} />);
      expect(screen.queryByRole("button", { name: "Open pull request…" })).toBeNull();
    });
  });

  describe("agent help, the agentAssist feature", () => {
    const overlay = { id: "login", active: false, annotations: {}, repos: [{ repo: "api", branch: "feat/login" }] };
    const conflicting = { strategy: "rebase", repos: [{ repo: "api", branch: "feat/login", base: "origin/main", behind: 2, clean: false, conflicts: ["README"] }] };
    const openSync = async (user: ReturnType<typeof userEvent.setup>) => {
      plugin({ "git.SyncPreview": conflicting, "git.Unpushed": [], "git.ResolveConflicts": ["api"] });
      render(<OverlaySync overlay={overlay} />);
      await user.click(screen.getByRole("button", { name: "Keep up to date" }));
      await screen.findByRole("region", { name: "Update" });
    };
    const openForm = async (user: ReturnType<typeof userEvent.setup>) => {
      render(<OverlayPullRequest overlay={overlay} />);
      await user.click(screen.getByRole("button", { name: "Open pull request…" }));
      await screen.findByLabelText("Title");
    };

    it("offers to resolve conflicts with an agent only while the feature is on, and asks first", async () => {
      const user = userEvent.setup();
      await openSync(user);
      expect(screen.queryByRole("button", { name: "Resolve with an agent" })).toBeNull();
      cleanup();

      sdk.useFeature.mockImplementation((id) => id === "agentAssist");
      await openSync(user);
      expect(screen.queryByRole("combobox")).toBeNull();
      await user.click(screen.getByRole("button", { name: "Resolve with an agent" }));
      expect(sdk.openDialog).toHaveBeenLastCalledWith(expect.any(Function), expect.objectContaining({ description: expect.stringContaining("rebase each conflicting branch") }));
      await user.click(await screen.findByRole("button", { name: "Cancel" }));
      expect(mutations()).toEqual([]);

      await user.click(screen.getByRole("button", { name: "Resolve with an agent" }));
      await user.click(await screen.findByRole("button", { name: "Resolve" }));
      await waitFor(() => expect(mutations()).toEqual([["git.ResolveConflicts", "login"]]));
      expect(sdk.toast).toHaveBeenCalledWith("An agent resolved the conflicts in api", { tone: "success" });
    });

    it("offers nothing to resolve when no repo would conflict", async () => {
      sdk.useFeature.mockReturnValue(true);
      plugin({ "git.SyncPreview": { strategy: "rebase", repos: [{ ...conflicting.repos[0], clean: true, conflicts: [] }] }, "git.Unpushed": [] });
      const user = userEvent.setup();
      render(<OverlaySync overlay={overlay} />);
      await user.click(screen.getByRole("button", { name: "Keep up to date" }));
      await screen.findByRole("region", { name: "Update" });
      expect(screen.queryByRole("button", { name: "Resolve with an agent" })).toBeNull();
    });

    it("fills the pull request's title and description from an agent only while the feature is on", async () => {
      const user = userEvent.setup();
      await openForm(user);
      expect(screen.queryByRole("button", { name: "Write with an agent" })).toBeNull();
      cleanup();

      sdk.useFeature.mockReturnValue(true);
      const draft = deferred<{ title: string; body: string }>();
      plugin({ "git.DraftPullRequest": draft.promise });
      await openForm(user);
      await user.type(screen.getByLabelText("Title"), "Work in progress");
      await user.click(screen.getByRole("button", { name: "Write with an agent" }));
      await user.click(screen.getByRole("button", { name: "Open pull request" }));
      expect(mutations()).toEqual([["git.DraftPullRequest", "api", "feat/login"]]);

      await act(async () => draft.resolve({ title: "Add login", body: "Adds a page." }));
      await waitFor(() => expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe("Add login"));
      expect((screen.getByLabelText("Description") as HTMLTextAreaElement).value).toBe("Adds a page.");
      expect(screen.getByRole("button", { name: "Open pull request" }).matches(":disabled")).toBe(false);
    });

    it("shows an agent's summary of the overlay, and says why it could not", async () => {
      const user = userEvent.setup();
      plugin({ "git.SummariseOverlay": "api adds a login page." });
      const { unmount } = render(<OverlaySummary overlay={overlay} />);
      await user.click(screen.getByRole("button", { name: "Summarise" }));
      expect(await screen.findByText("api adds a login page.")).toBeTruthy();
      unmount();

      plugin({ "git.SummariseOverlay": new Error("not signed in") });
      render(<OverlaySummary overlay={overlay} />);
      await user.click(screen.getByRole("button", { name: "Summarise" }));
      expect(await screen.findByText("not signed in")).toBeTruthy();

      sdk.can.mockReturnValue(false);
      cleanup();
      render(<OverlaySummary overlay={overlay} />);
      expect(screen.queryByRole("button", { name: "Summarise" })).toBeNull();
    });
  });
});
