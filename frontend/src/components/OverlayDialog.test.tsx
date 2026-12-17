// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { api } from "@/lib/api";
import { OverlayDialog } from "./OverlayDialog";

vi.mock("@/lib/api", () => ({
  api: {
    repoNames: vi.fn(),
    repoBranches: vi.fn(),
    fetchRepo: vi.fn(),
    saveOverlay: vi.fn(),
  },
}));


describe("OverlayDialog", () => {

  it("needs a name and a branch for every repo before it can create the overlay", async () => {
    const user = userEvent.setup();
    vi.mocked(api.repoNames).mockResolvedValue(["constructor", "web"]);
    vi.mocked(api.repoBranches).mockResolvedValue([]);
    render(
      <OverlayDialog trigger="New overlay" title="New overlay" onSaved={vi.fn()} />,
    );

    await user.click(screen.getByRole("button", { name: "New overlay" }));
    const create = await screen.findByRole("button", { name: "Create overlay" });
    expect((create as HTMLButtonElement).disabled).toBe(true);

    await user.type(screen.getByLabelText("Name"), "accounts-admin");
    await user.click(await screen.findByRole("checkbox", { name: "constructor" }));
    expect((create as HTMLButtonElement).disabled).toBe(true);

    await user.type(screen.getByRole("combobox", { name: "Branch for constructor" }), "feature/admin");
    await waitFor(() => expect((create as HTMLButtonElement).disabled).toBe(false));
  });

  it("saves named steps in order and drops blank ones", async () => {
    const user = userEvent.setup();
    vi.mocked(api.repoNames).mockResolvedValue(["api"]);
    vi.mocked(api.repoBranches).mockResolvedValue([]);
    vi.mocked(api.saveOverlay).mockResolvedValue("review");
    render(
      <OverlayDialog trigger="New overlay" title="New overlay" onSaved={vi.fn()} />,
    );

    await user.click(screen.getByRole("button", { name: "New overlay" }));
    const create = await screen.findByRole("button", { name: "Create overlay" });
    await user.type(await screen.findByLabelText("Name"), "accounts-admin");
    await user.click(await screen.findByRole("checkbox", { name: "api" }));
    await user.type(screen.getByRole("combobox", { name: "Branch for api" }), "feature/admin");
    await waitFor(() => expect((create as HTMLButtonElement).disabled).toBe(false));

    await user.click(screen.getByText(/^Steps/));
    const addButtons = screen.getAllByRole("button", { name: "Add step" });
    await user.click(addButtons[0]);
    await user.type(screen.getByLabelText("Before activating step 1 name"), "build");
    await user.type(screen.getByLabelText("Before activating step 1 command"), "vpr build");
    await user.click(addButtons[0]);
    await user.type(screen.getByLabelText("Before activating step 2 command"), "   ");
    await user.click(addButtons[1]);
    await user.type(screen.getByLabelText("After activating step 1 command"), "vp i");

    await user.click(await screen.findByRole("button", { name: "Create overlay" }));
    await waitFor(() => expect(api.saveOverlay).toHaveBeenCalled());
    const [, , repos] = vi.mocked(api.saveOverlay).mock.calls[0];
    expect(repos).toEqual([
      {
        repo: "api",
        branch: "feature/admin",
        pre: [{ name: "build", run: "vpr build" }],
        post: [{ name: "", run: "vp i" }],
      },
    ]);
  });

  it("keeps multi-line steps and saves them in the order they were moved to", async () => {
    const user = userEvent.setup();
    vi.mocked(api.repoNames).mockResolvedValue(["api"]);
    vi.mocked(api.repoBranches).mockResolvedValue([]);
    vi.mocked(api.saveOverlay).mockResolvedValue("accounts-admin");
    render(
      <OverlayDialog
        trigger="Edit"
        title="Edit overlay"
        overlay={{
          id: "feature", active: false, env: {}, worktrees: [], services: [], lastActive: 0,
          repos: [{ repo: "api", branch: "feature/a", pre: [{ name: "first", run: "make" }] }],
        }}
        onSaved={vi.fn()}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Edit" }));
    expect(await screen.findByText("1 before")).toBeTruthy();
    await user.click(screen.getAllByRole("button", { name: "Add step" })[0]);
    await user.type(screen.getByLabelText("Before activating step 2 name"), "second");
    await user.type(screen.getByLabelText("Before activating step 2 command"), "cd web{Enter}npm ci{Enter}");
    await user.click(screen.getByRole("button", { name: "Move before activating step 2 up" }));

    await user.click(screen.getByRole("button", { name: "Save overlay" }));
    await waitFor(() => expect(api.saveOverlay).toHaveBeenCalled());
    const calls = vi.mocked(api.saveOverlay).mock.calls;
    const [, , repos] = calls[calls.length - 1];
    expect(repos[0].pre).toEqual([{ name: "second", run: "cd web\nnpm ci" }, { name: "first", run: "make" }]);
  });

  it("fills in the overlay folder with a button and saves the variable", async () => {
    const user = userEvent.setup();
    vi.mocked(api.repoNames).mockResolvedValue(["api"]);
    vi.mocked(api.repoBranches).mockResolvedValue([]);
    vi.mocked(api.saveOverlay).mockResolvedValue("feature");
    render(
      <OverlayDialog trigger="New overlay" title="New overlay" onSaved={vi.fn()} />,
    );

    await user.click(screen.getByRole("button", { name: "New overlay" }));
    const create = await screen.findByRole("button", { name: "Create overlay" });
    await user.type(await screen.findByLabelText("Name"), "accounts-admin");
    await user.click(await screen.findByRole("checkbox", { name: "api" }));

    await user.click(screen.getByRole("button", { name: "Add variable" }));
    await user.type(screen.getByLabelText("Variable 1 name"), "OVERLAY_DIR");
    await user.click(screen.getByRole("button", { name: "Overlay folder" }));
    await user.click(screen.getByRole("button", { name: "Add variable" }));
    await user.click(screen.getByRole("button", { name: "Add variable" }));
    await user.type(screen.getByLabelText("Variable 3 name"), "OVERLAY_DIR");
    expect(screen.getByText("OVERLAY_DIR is set more than once.")).toBeTruthy();
    await user.clear(screen.getByLabelText("Variable 3 name"));

    await user.type(screen.getByRole("combobox", { name: "Branch for api" }), "feature/admin");
    await waitFor(() => expect((create as HTMLButtonElement).disabled).toBe(false));
    await user.click(screen.getByText(/Set for this overlay/));
    await user.click(await screen.findByRole("button", { name: "Create overlay" }));

    await waitFor(() => expect(api.saveOverlay).toHaveBeenCalled());
    const calls = vi.mocked(api.saveOverlay).mock.calls;
    expect(calls[calls.length - 1][3]).toEqual({ OVERLAY_DIR: "{overlay}" });
  });

  it("filters the repo list as you search, and keeps included repos visible", async () => {
    const user = userEvent.setup();
    vi.mocked(api.repoNames).mockResolvedValue(["api", "web", "worker"]);
    vi.mocked(api.repoBranches).mockResolvedValue([]);
    render(
      <OverlayDialog trigger="New overlay" title="New overlay" onSaved={vi.fn()} />,
    );

    await user.click(screen.getByRole("button", { name: "New overlay" }));
    await user.click(await screen.findByRole("checkbox", { name: "api" }));
    await user.type(await screen.findByLabelText("Search repos"), "WO");

    expect(screen.getByRole("checkbox", { name: "worker" })).toBeTruthy();
    expect(screen.queryByRole("checkbox", { name: "web" })).toBeNull();
    expect(screen.getByRole("checkbox", { name: "api" })).toBeTruthy();
  });
});
