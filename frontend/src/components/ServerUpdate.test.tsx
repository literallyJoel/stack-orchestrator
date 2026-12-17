// @vitest-environment jsdom
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { appUpdateApi, clientPluginApi, connectionApi, type ConnectionState, type ServerUpdateProgress } from "@/lib/api";
import { closeServerUpdate } from "@/lib/serverUpdate";
import { deferred, emit } from "@/test/events";
import { ServerUpdate, ServerUpdateDialog, ServerVersionNotice } from "./ServerUpdate";

vi.mock("@/lib/host", async () => ({
  onEvent: (await import("@/test/events")).onEvent,
  openURL: vi.fn(),
  capabilities: { updates: true },
  kind: "desktop",
}));
vi.mock("@/lib/api", () => ({
  connectionApi: { updateServer: vi.fn() },
  appUpdateApi: { notes: vi.fn().mockResolvedValue([]), install: vi.fn() },
  clientPluginApi: { appUpdate: vi.fn() },
}));
vi.mock("./ServerConnection", () => ({ ServerConnectionTrigger: ({ children }: { children?: React.ReactNode }) => <button type="button">{children}</button> }));

type Update = NonNullable<ConnectionState["update"]>;
const state: ConnectionState = { target: { id: "vps", transport: "ssh", label: "VPS" }, label: "VPS", local: false, status: "connected" };
const serverOlder: Update = { appVersion: "v0.5.0", serverVersion: "v0.4.0", releaseUrl: "https://example.test/v0.5.0", required: true, updateApp: false, automatic: true };
const serverNewer: Update = { appVersion: "v0.5.0", serverVersion: "v0.6.0", required: true, updateApp: true, releaseUrl: "https://example.test/v0.6.0", automatic: true };

const labels = ["Check the server and its jobs", "Download and verify v0.5.0 on the server", "Install it and restart the server", "Reconnect and confirm the version"];
const progress = (states: string[], over: Partial<ServerUpdateProgress> = {}): ServerUpdateProgress => ({
  server: "VPS", version: "v0.5.0", steps: labels.map((label, i) => ({ label, state: states[i] ?? "pending" })), ...over,
});

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  vi.mocked(clientPluginApi.appUpdate).mockResolvedValue(null);
});
afterEach(() => act(() => closeServerUpdate()));

async function startUpdate(user: ReturnType<typeof userEvent.setup>) {
  const call = deferred<ServerUpdateProgress>();
  vi.mocked(connectionApi.updateServer).mockReturnValue(call.promise);
  render(<><ServerUpdate state={state} update={serverOlder} /><ServerUpdateDialog /></>);
  expect(screen.getAllByRole("definition").map((item) => item.textContent)).toEqual(["v0.4.0", "v0.5.0"]);
  await user.click(screen.getByRole("button", { name: "Update server" }));
  return call;
}

const step = (label: string) => screen.getByText(label).closest("li")!;

it("shows each step of a server update as it happens, and the server's new version", async () => {
  const user = userEvent.setup();
  const call = await startUpdate(user);
  const dialog = await screen.findByRole("dialog", { name: "Updating the server" });
  expect(within(dialog).getByText("Starting…")).toBeTruthy();

  act(() => emit("server-update:progress", progress(["done", "running"], {
    steps: progress(["done", "running"]).steps.map((s, i) => i === 0 ? { ...s, detail: "It runs v0.4.0, with no jobs running." } : s),
  })));
  expect(step(labels[0]).dataset.state).toBe("done");
  expect(within(step(labels[0])).getByText("It runs v0.4.0, with no jobs running.")).toBeTruthy();
  expect(step(labels[1]).dataset.state).toBe("running");
  expect(step(labels[1]).textContent).toContain("In progress");
  expect(step(labels[3]).dataset.state).toBe("pending");
  // Hidden while it runs, it carries on, and the page's button brings it back.
  await user.click(screen.getByRole("button", { name: "Hide" }));
  expect(screen.queryByRole("dialog")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Updating…" }));
  expect(step(labels[1]).dataset.state).toBe("running");
  expect(connectionApi.updateServer).toHaveBeenCalledTimes(1);

  await act(async () => call.resolve(progress(["done", "done", "done", "done"])));
  expect(step(labels[3]).dataset.state).toBe("done");
  expect(screen.getByRole("dialog", { name: "Server updated" })).toBeTruthy();
  expect(screen.getByText("VPS now runs v0.5.0.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "Done" }));
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("says which step failed and why, and tries again", async () => {
  const user = userEvent.setup();
  const failed = progress(["done", "failed"]);
  failed.steps[1].detail = "the v0.5.0 release has no checksum for stack-orchestrator-server-linux-arm64.tar.gz";
  const call = await startUpdate(user);
  act(() => emit("server-update:progress", progress(["done", "running"])));
  await act(async () => call.resolve(failed));
  expect(await screen.findByRole("dialog", { name: "The server wasn’t updated" })).toBeTruthy();
  expect(step(labels[1]).dataset.state).toBe("failed");
  expect(within(step(labels[1])).getByText(/has no checksum/)).toBeTruthy();
  expect(screen.queryByRole("alert")).toBeNull();

  vi.mocked(connectionApi.updateServer).mockResolvedValueOnce(progress(["done", "done", "done", "done"]));
  await user.click(screen.getByRole("button", { name: "Try again" }));
  expect(connectionApi.updateServer).toHaveBeenCalledTimes(2);
});

it("explains that running jobs keep the server from updating", async () => {
  const user = userEvent.setup();
  const blocked = progress(["failed"], { jobsRunning: true });
  blocked.steps[0].detail = "jobs are running on the server: 1 running";
  vi.mocked(connectionApi.updateServer).mockResolvedValue(blocked);
  render(<><ServerUpdate state={state} update={serverOlder} /><ServerUpdateDialog /></>);
  await user.click(screen.getByRole("button", { name: "Update server" }));
  expect((await screen.findByRole("alert")).textContent).toBe("Jobs are running on VPS, so it can’t be updated yet. Wait for them to finish, or cancel them, then try again.");
  expect(screen.queryByText(blocked.steps[0].detail)).toBeNull();
  expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy();
});

it("reports a failure before any step", async () => {
  const user = userEvent.setup();
  vi.mocked(connectionApi.updateServer).mockRejectedValue(new Error("the server is not connected"));
  render(<><ServerUpdate state={state} update={serverOlder} /><ServerUpdateDialog /></>);
  await user.click(screen.getByRole("button", { name: "Update server" }));
  expect((await screen.findByRole("alert")).textContent).toBe("the server is not connected");
  expect(screen.queryByText("Starting…")).toBeNull();
});

it("asks to update this app to a newer server's exact version before connecting", async () => {
  const user = userEvent.setup();
  vi.mocked(appUpdateApi.install).mockReturnValue(new Promise(() => {}) as ReturnType<typeof appUpdateApi.install>);
  render(<ServerUpdate state={state} update={serverNewer} />);
  expect(screen.getAllByRole("definition").map((item) => item.textContent)).toEqual(["v0.5.0", "v0.6.0"]);
  expect(screen.getByRole("heading", { name: "Update this app" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Update server" })).toBeNull();
  expect(screen.getByRole("button", { name: "Use another server" })).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Update and restart" }));
  expect(appUpdateApi.install).toHaveBeenCalledWith("v0.6.0");
});

it("explains the manual steps for a development build", () => {
  render(<ServerUpdate state={state} update={{ ...serverOlder, releaseUrl: undefined, appVersion: "dev", automatic: false, manual: "Build the server from the same revision." }} />);
  expect(screen.queryByRole("button", { name: "Update server" })).toBeNull();
  expect(screen.getByText("Build the server from the same revision.")).toBeTruthy();
});

it("names the checkout a development build builds the server from", () => {
  render(<ServerUpdate state={state} update={{ ...serverOlder, releaseUrl: undefined, appVersion: "dev", serverVersion: "dev", source: "/home/me/stack-orchestrator" }} />);
  expect(screen.getByText("/home/me/stack-orchestrator")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Update server" })).toBeTruthy();
});

it("waits for jobs on this computer's server instead of asking to restart it", () => {
  const local: ConnectionState = { target: { id: "local", transport: "local" }, label: "this computer", local: true, status: "connected", restartPending: true };
  render(<ServerUpdate state={local} update={{ ...serverOlder, releaseUrl: undefined, appVersion: "v1.2.0", serverVersion: "v1.1.0" }} />);
  expect(screen.getByText(/restarts with this app’s version by itself once they finish/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Restart server" })).toBeNull();
});

it("offers, when the app can still use the server, to update whichever is older", async () => {
  const user = userEvent.setup();
  vi.mocked(connectionApi.updateServer).mockResolvedValue(progress(["done","done","done","done"]));
  const { unmount } = render(<><ServerVersionNotice state={{ ...state, update: { ...serverOlder, required: false } }} /><ServerUpdateDialog /></>);
  expect(screen.getByText("App v0.5.0, VPS v0.4.0")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Update server" }));
  expect(connectionApi.updateServer).toHaveBeenCalled();
  expect(appUpdateApi.notes).toHaveBeenCalledWith("", "v0.4.0", "v0.5.0");
  unmount();
  act(() => closeServerUpdate());

  render(<ServerVersionNotice state={{ ...state, update: { ...serverNewer, required: false } }} />);
  await user.click(screen.getByRole("button", { name: "Update app…" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Update this app" }));
  expect(dialog.getByRole("button", { name: "Update and restart" })).toBeTruthy();
  expect(appUpdateApi.notes).toHaveBeenCalledWith("", "v0.5.0", "v0.6.0");
});

it("stays dismissed for the same two versions only", async () => {
  const user = userEvent.setup();
  const offered = { ...state, update: { ...serverOlder, required: false } };
  const { unmount } = render(<ServerVersionNotice state={offered} />);
  await user.click(screen.getByRole("button", { name: "Dismiss the version notice" }));
  expect(screen.queryByRole("status")).toBeNull();
  unmount();

  const { unmount: again } = render(<ServerVersionNotice state={offered} />);
  expect(screen.queryByRole("status")).toBeNull();
  again();
  render(<ServerVersionNotice state={{ ...offered, update: { ...offered.update, serverVersion: "v0.4.1" } }} />);
  expect(screen.getByText("App v0.5.0, VPS v0.4.1")).toBeTruthy();
});

it("keeps dismissal local to a server even if browser storage is unavailable", async () => {
  const user = userEvent.setup();
  const offered = { ...state, update: { ...serverOlder, required: false } };
  const other = { ...offered, label: "Other", target: { ...state.target, id: "other" } };
  const storage = vi.spyOn(window, "localStorage", "get").mockImplementation(() => { throw new Error("blocked"); });
  try {
    const { rerender } = render(<ServerVersionNotice state={offered} />);
    await user.click(screen.getByRole("button", { name: "Dismiss the version notice" }));
    expect(screen.queryByRole("status")).toBeNull();
    rerender(<ServerVersionNotice state={other} />);
    expect(screen.getByText("App v0.5.0, Other v0.4.0")).toBeTruthy();
    rerender(<ServerVersionNotice state={offered} />);
    expect(screen.queryByRole("status")).toBeNull();
  } finally {
    storage.mockRestore();
  }
});
it("leaves a server it can't use to the update page", () => {
  render(<ServerVersionNotice state={{ ...state, update: serverOlder }} />);
  expect(screen.queryByRole("status")).toBeNull();
});
