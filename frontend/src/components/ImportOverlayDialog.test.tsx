// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { api, type ImportRepo, type JobInfo, type OverlayImport } from "@/lib/api";
import { JobsContext } from "@/lib/inlineJob";
import { asAdmin } from "@/test/permissions";
import { ImportOverlayDialog } from "./ImportOverlayDialog";

asAdmin();

vi.mock("@/lib/api", () => ({
  api: {
    previewOverlayImport: vi.fn(),
    importOverlay: vi.fn(),
    cloneRepo: vi.fn(),
    jobOutput: vi.fn().mockResolvedValue([]),
  },
}));

const job = (status: JobInfo["status"]): JobInfo => ({ id: "j1", status, title: "t", startedAt: "", endedAt: "" });

function repo(fields: Partial<ImportRepo>): ImportRepo {
  return { origin: "", sharedAs: "", branch: "feat/checkout", repo: "", ...fields };
}

const matched: OverlayImport = {
  name: "checkout",
  freeName: "checkout",
  repos: [
    repo({ origin: "git@github.com:acme/web.git", sharedAs: "frontend", repo: "web", matchedBy: "origin", branchSource: "origin" }),
    repo({ sharedAs: "notes", repo: "notes", matchedBy: "name", branchSource: "local" }),
  ],
};

async function review(preview: OverlayImport, jobs: JobInfo[] = []) {
  const user = userEvent.setup();
  vi.mocked(api.previewOverlayImport).mockReset().mockResolvedValue(preview);
  vi.mocked(api.importOverlay).mockReset().mockResolvedValue(job("running"));
  const view = render(<JobsContext.Provider value={jobs}><ImportOverlayDialog /></JobsContext.Provider>);
  await user.click(screen.getByRole("button", { name: "Import…" }));
  await user.click(screen.getByLabelText("Shared overlay"));
  await user.paste('{"stackOrchestratorOverlay": 1}');
  await user.click(screen.getByRole("button", { name: "Review" }));
  await screen.findByRole("heading", { name: `Import ${preview.name}` });
  return { user, view };
}

describe("ImportOverlayDialog", () => {
  it("says how each repo matched and where its branch is, before anything changes", async () => {
    await review(matched);

    expect(api.previewOverlayImport).toHaveBeenCalledWith('{"stackOrchestratorOverlay": 1}');
    expect(screen.getByText("Matched by origin to your web folder")).toBeTruthy();
    expect(screen.getByText("Matched to notes by folder name, with no origin to compare")).toBeTruthy();
    expect(screen.getByText("On origin, updated when added")).toBeTruthy();
    expect(screen.getByText("Branch is here")).toBeTruthy();
    expect(api.importOverlay).not.toHaveBeenCalled();
  });

  it("offers a clone for a repo the workspace lacks, and can add once it is cloned", async () => {
    const missing: OverlayImport = {
      ...matched,
      repos: [repo({ origin: "git@github.com:acme/api.git", sharedAs: "api", cloneFolder: "api", remoteHasBranch: true }), ...matched.repos],
    };
    const { user, view } = await review(missing);
    expect((screen.getByRole("button", { name: "Add" }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText("Not in your workspace")).toBeTruthy();

    vi.mocked(api.cloneRepo).mockResolvedValue(job("running"));
    vi.mocked(api.previewOverlayImport).mockResolvedValue({
      ...matched,
      repos: [repo({ origin: "git@github.com:acme/api.git", sharedAs: "api", repo: "api", matchedBy: "origin", branchSource: "origin" }), ...matched.repos],
    });
    await user.click(screen.getByRole("button", { name: "Clone" }));
    expect(api.cloneRepo).toHaveBeenCalledWith("git@github.com:acme/api.git");
    view.rerender(<JobsContext.Provider value={[job("succeeded")]}><ImportOverlayDialog /></JobsContext.Provider>);

    await waitFor(() => expect((screen.getByRole("button", { name: "Add" }) as HTMLButtonElement).disabled).toBe(false));
    expect(screen.getByText("Matched by origin")).toBeTruthy();
  });

  it("explains a repo git cannot reach instead of offering a clone", async () => {
    await review({
      ...matched,
      repos: [repo({ origin: "git@github.com:acme/secret.git", sharedAs: "secret", cloneFolder: "secret", cloneProblem: "Git can't reach it with your credentials: Permission denied (publickey)." })],
    });

    expect(screen.getByText(/Permission denied \(publickey\)/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Clone" })).toBeNull();
  });

  it("allows saving a shared overlay for later when one branch is already in use", async () => {
    const problem = "Overlay checkout-v1 already uses this branch.";
    const { user } = await review({
      ...matched,
      repos: [matched.repos[0], { ...matched.repos[1], applyProblem: problem }],
    });
    expect(screen.getByText(problem)).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Add and apply" }));
    expect(api.importOverlay).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Add" }));
    expect(api.importOverlay).toHaveBeenCalledWith(expect.any(String), "checkout", false, false);
  });

  it("keeps shared steps only when they are accepted", async () => {
    const withSteps: OverlayImport = {
      ...matched,
      repos: [{ ...matched.repos[0], pre: [{ name: "Install", run: "npm ci" }] }, matched.repos[1]],
    };
    const first = await review(withSteps);
    expect(screen.getByText("npm ci")).toBeTruthy();

    await first.user.click(screen.getByRole("button", { name: "Add" }));
    expect(api.importOverlay).toHaveBeenLastCalledWith('{"stackOrchestratorOverlay": 1}', "checkout", false, false);
    first.view.unmount();

    const { user } = await review(withSteps);
    await user.click(screen.getByRole("checkbox", { name: /Keep these steps/ }));
    await user.click(screen.getByRole("button", { name: "Add and apply" }));
    expect(api.importOverlay).toHaveBeenLastCalledWith('{"stackOrchestratorOverlay": 1}', "checkout", true, true);
  });

  it("names a clash and starts from a free name", async () => {
    const { user } = await review({ ...matched, freeName: "checkout-2" });

    expect(screen.getByText(/is taken here, so this one is named checkout-2/)).toBeTruthy();
    expect((screen.getByLabelText("Name") as HTMLInputElement).value).toBe("checkout-2");
    await user.click(screen.getByRole("button", { name: "Add" }));
    expect(api.importOverlay).toHaveBeenLastCalledWith(expect.any(String), "checkout-2", false, false);
  });

  it("discards a delayed review when the pasted overlay has changed", async () => {
    const user = userEvent.setup();
    let finish!: (preview: OverlayImport) => void;
    const pending = new Promise<OverlayImport>((resolve) => { finish = resolve; });
    vi.mocked(api.previewOverlayImport).mockReset().mockReturnValueOnce(pending).mockResolvedValue(matched);
    render(<ImportOverlayDialog />);
    await user.click(screen.getByRole("button", { name: "Import…" }));
    const field = screen.getByLabelText("Shared overlay");
    await user.type(field, "first");
    await user.click(screen.getByRole("button", { name: "Review" }));
    await user.clear(field);
    await user.type(field, "second");
    await act(async () => finish({ ...matched, name: "first" }));

    expect(screen.queryByRole("button", { name: "Add" })).toBeNull();
    await user.click(screen.getByRole("button", { name: "Review" }));
    expect(api.previewOverlayImport).toHaveBeenLastCalledWith("second");
    expect(await screen.findByRole("heading", { name: "Import checkout" })).toBeTruthy();
  });

  it("shows why pasted text cannot be imported", async () => {
    const user = userEvent.setup();
    vi.mocked(api.previewOverlayImport).mockReset().mockRejectedValue(new Error("this is not a shared overlay"));
    render(<ImportOverlayDialog />);
    await user.click(screen.getByRole("button", { name: "Import…" }));
    await user.click(screen.getByLabelText("Shared overlay"));
    await user.paste("feat/checkout in web");
    await user.click(screen.getByRole("button", { name: "Review" }));

    expect((await screen.findByRole("alert")).textContent).toContain("this is not a shared overlay");
  });
});
