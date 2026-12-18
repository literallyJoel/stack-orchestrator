// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { emit } from "@/test/events";
import DashboardCard from "../../../plugins/deploy/ui/src/DashboardCard.jsx";
import DeployAction from "../../../plugins/deploy/ui/src/DeployAction.jsx";
import Deployments from "../../../plugins/deploy/ui/src/Deployments.jsx";

// The SDK is the boundary: the plugin's methods, the app's jobs, events and
// dialogs are played here.
const sdk = vi.hoisted(() => ({
  call: vi.fn(),
  can: vi.fn((_method: string) => true),
  toast: vi.fn(),
  useJob: vi.fn((_id: string) => ({ lines: [] as string[] })),
  useJobs: vi.fn((): { id: string; status: string }[] => []),
  openDialog: vi.fn(),
  onEvent: vi.fn<(name: string, fn: (data: unknown) => void) => () => void>(),
  PluginSlot: vi.fn((_props: { name: string; props: object }) => null),
}));
vi.mock("@stack-orchestrator/ui-sdk", async () => {
  const { onEvent } = await import("@/test/events");
  sdk.onEvent.mockImplementation((name, fn) => onEvent(name, (e: { data: unknown }) => fn(e.data)));
  return sdk;
});

const rollout = (over: object) => ({
  stack: "shop", kind: "rollout", ref: "v1", job: "j1", status: "succeeded",
  startedAt: "2026-12-10T09:00:00Z", endedAt: "2026-12-10T09:05:00Z", previous: { api: "sha256:old" }, ...over,
});
const v2 = rollout({ ref: "v2", job: "j2" });
const failed = rollout({ ref: "v3", job: "j3", status: "failed", error: "the migration failed", previous: undefined });

/** Answers the deploy.* methods with one stack, "shop", in the given state. */
function plugin(status: object, history: object[]) {
  sdk.call.mockImplementation((method: string) => {
    if (method === "deploy.Overview") return Promise.resolve([{ id: "shop", name: "Shop", status, history }]);
    if (method === "deploy.Status") return Promise.resolve(status);
    return Promise.resolve(rollout({}));
  });
}

const mutations = () => sdk.call.mock.calls.filter(([method]) => method !== "deploy.Overview" && method !== "deploy.Status");

describe("Deploy UI", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    sdk.useJobs.mockReturnValue([]);
    sdk.can.mockReturnValue(true);
    // Draws a dialog's content on the page, and resolves with what closes it.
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
  });

  describe("Deployments page", () => {
    it("lists each stack's current version and history", async () => {
      plugin({ current: v2, running: null }, [v2, failed, rollout({})]);
      render(<Deployments />);
      expect(await screen.findByText(/Last deployed v2 on/)).toBeTruthy();
      const rows = within(screen.getByRole("table")).getAllByRole("row").slice(1);
      expect(rows.map((row) => row.textContent)).toEqual([
        expect.stringContaining("v2"),
        expect.stringContaining("the migration failed"),
        expect.stringContaining("v1"),
      ]);
    });

    it("keeps the last success after cancellation and makes the underlying error available", async () => {
      plugin({ current: v2, running: null }, [{ ...failed, status: "cancelled", error: "swap web: context canceled" }, v2]);
      render(<Deployments />);
      await screen.findByText(/Last deployed v2/);
      const row = screen.getByRole("row", { name: /v3/ });
      expect(within(row).getByText("cancelled")).toBeTruthy();
      await userEvent.click(within(row).getByText("Details"));
      expect(within(row).getByText("swap web: context canceled")).toBeTruthy();
    });

    it("refreshes when a newer job replaces a finished job in a full list", async () => {
      sdk.useJobs.mockReturnValue([{ id: "j1", status: "succeeded" }]);
      plugin({ current: rollout({}), running: null }, [rollout({})]);
      const page = render(<Deployments />);
      await screen.findByText(/Last deployed v1 on/);

      sdk.useJobs.mockReturnValue([{ id: "j2", status: "succeeded" }]);
      plugin({ current: v2, running: null }, [v2, rollout({})]);
      page.rerender(<Deployments />);
      expect(await screen.findByText(/Last deployed v2 on/)).toBeTruthy();
    });

    it("draws the preview slot for a stack that has been deployed, with no ref", async () => {
      plugin({ current: v2, running: null }, [v2]);
      render(<Deployments />);
      await screen.findByText(/Last deployed v2 on/);
      expect(sdk.PluginSlot).toHaveBeenCalledWith({ name: "deploy.rolloutPreview", props: { stack: "shop", gitRef: "" } }, undefined);

      sdk.PluginSlot.mockClear();
      plugin({ current: null, running: null }, []);
      render(<Deployments />);
      await screen.findByText("Nothing has been deployed yet.");
      expect(sdk.PluginSlot).not.toHaveBeenCalled();
    });

    it("rolls back after confirming, and not when the dialog is dismissed", async () => {
      plugin({ current: v2, running: null }, [v2, rollout({})]);
      render(<Deployments />);
      await userEvent.click(await screen.findByRole("button", { name: "Rollback" }));
      await userEvent.click(await screen.findByRole("button", { name: "Cancel" }));
      expect(mutations()).toEqual([]);

      await userEvent.click(screen.getByRole("button", { name: "Rollback" }));
      await userEvent.click(await screen.findByRole("button", { name: "Roll back" }));
      await waitFor(() => expect(mutations()).toEqual([["deploy.Rollback", "shop"]]));
      expect(sdk.toast).toHaveBeenCalledWith("Rolled shop back", { tone: "success" });
    });

    it("cannot roll back a stack with nothing to go back to, or while it rolls out", async () => {
      plugin({ current: rollout({ previous: undefined }), running: null }, [rollout({ previous: undefined })]);
      const { unmount } = render(<Deployments />);
      expect(((await screen.findByRole("button", { name: "Rollback" })) as HTMLButtonElement).disabled).toBe(true);
      unmount();

      plugin({ current: v2, running: rollout({ job: "j4", status: "running", endedAt: "0001-01-01T00:00:00Z" }) }, [v2]);
      render(<Deployments />);
      expect(((await screen.findByRole("button", { name: "Rollback" })) as HTMLButtonElement).disabled).toBe(true);
    });

    it("hides Rollback from a role that may not roll back", async () => {
      sdk.can.mockImplementation((method) => method !== "deploy.Rollback");
      plugin({ current: v2, running: null }, [v2]);
      render(<Deployments />);
      await screen.findByText(/Last deployed v2 on/);
      expect(screen.queryByRole("button", { name: "Rollback" })).toBeNull();
    });

    it("follows a rollout's phases and what the gates answered as events come in", async () => {
      plugin({ current: v2, running: rollout({ ref: "v4", job: "j4", status: "running" }) }, [v2]);
      render(<Deployments />);
      await screen.findByText(/Deploying v4/);
      // The page listens from an effect, which can run after its text is drawn,
      // and an event sent before then is lost.
      await waitFor(() => expect(sdk.onEvent).toHaveBeenCalledWith("deploy.phase", expect.any(Function)));
      expect(screen.queryByRole("list", { name: "Phases" })).toBeNull(); // nothing has reached a swap yet

      const phase = (over: object) => ({ stack: "shop", job: "j4", service: "api", point: "swap.beforeSwitch", status: "running", ...over });
      act(() => emit("deploy.phase", phase({})));
      const list = await screen.findByRole("list", { name: "Phases" });
      expect(list.textContent).toContain("api: Before the switch");
      expect(within(list).getByText("running")).toBeTruthy();

      act(() => emit("deploy.phase", phase({ status: "refused", reason: "the migration failed" })));
      expect(within(list).queryByText("running")).toBeNull();
      expect(within(list).getByText("refused")).toBeTruthy();
      expect(within(list).getByText("the migration failed")).toBeTruthy();

      // Another rollout's phases are not this one's.
      act(() => emit("deploy.phase", phase({ job: "other", point: "swap.healthy" })));
      expect(within(list).getAllByRole("listitem")).toHaveLength(1);
    });
  });

  describe("Deploy action", () => {
    it("asks for the ref and starts the rollout with it", async () => {
      plugin({ current: null, running: null }, []);
      render(<DeployAction stack={{ id: "shop", active: true }} />);
      await userEvent.click(screen.getByRole("button", { name: "Deploy" }));
      const submit = await screen.findByRole("button", { name: "Deploy" });
      expect((submit as HTMLButtonElement).disabled).toBe(true); // no ref yet
      await userEvent.type(screen.getByLabelText("Git ref"), " origin/main ");
      await userEvent.click(submit);
      await waitFor(() => expect(mutations()).toEqual([["deploy.Rollout", "shop", "origin/main"]]));
    });

    it("draws the preview slot with the ref once there is one", async () => {
      plugin({ current: null, running: null }, []);
      render(<DeployAction stack={{ id: "shop", active: true }} />);
      await userEvent.click(screen.getByRole("button", { name: "Deploy" }));
      await screen.findByLabelText("Git ref");
      expect(sdk.PluginSlot).not.toHaveBeenCalled();

      await userEvent.type(screen.getByLabelText("Git ref"), " v2 ");
      expect(sdk.PluginSlot).toHaveBeenLastCalledWith({ name: "deploy.rolloutPreview", props: { stack: "shop", gitRef: "v2" } }, undefined);
    });

    it("is hidden from a role that may not deploy", () => {
      sdk.can.mockImplementation((method) => method !== "deploy.Rollout");
      render(<DeployAction stack={{ id: "shop", active: true }} />);
      expect(screen.queryByRole("button")).toBeNull();
    });
  });

  describe("Dashboard card", () => {
    it("shows the running rollout and rolls the stack back", async () => {
      plugin({ current: v2, running: null }, [v2]);
      render(<DashboardCard stack={{ id: "shop", active: true }} />);
      expect(await screen.findByText("v2")).toBeTruthy();
      await userEvent.click(screen.getByRole("button", { name: "Rollback" }));
      await userEvent.click(await screen.findByRole("button", { name: "Roll back" }));
      await waitFor(() => expect(mutations()).toEqual([["deploy.Rollback", "shop"]]));
    });

    it("shows a rollout in progress", async () => {
      plugin({ current: null, running: rollout({ ref: "v4", job: "j4", status: "running" }) }, []);
      render(<DashboardCard stack={{ id: "shop", active: true }} />);
      expect(await screen.findByText(/Deploying v4/)).toBeTruthy();
    });
  });
});
