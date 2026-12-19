// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { deferred } from "@/test/events";
import MigrationsAction from "../../../plugins/deploy-migrations/ui/src/MigrationsAction.jsx";
import { joinCommand, splitCommand } from "../../../plugins/deploy-migrations/ui/src/command.js";

// The SDK is the boundary: the plugin's methods and the app's dialogs and
// toasts are played here.
const sdk = vi.hoisted(() => ({
  call: vi.fn(),
  can: vi.fn((_method: string) => true),
  toast: vi.fn(),
  openDialog: vi.fn(),
}));
vi.mock("@stack-orchestrator/ui-sdk", async () => ({ ...sdk, ...await import("@/components/Select") }));

type Migration = { service: string; command: string[] };

/** Answers deploy-migrations.Get for a stack with two services and the given migration. */
function plugin(migration: Migration | null) {
  sdk.call.mockImplementation((method: string) =>
    Promise.resolve(method === "deploy-migrations.Get" ? { services: ["api", "web"], migration } : null),
  );
}
const mutations = () => sdk.call.mock.calls.filter(([method]) => method !== "deploy-migrations.Get");

/** Opens the dialog from the stack's Migrations button. */
async function open() {
  render(<MigrationsAction stack={{ id: "shop", active: true }} />);
  await userEvent.click(screen.getByRole("button", { name: "Migrations" }));
}

describe("splitCommand", () => {
  it("takes one argument per line, keeping spaces and quotes inside it", () => {
    expect(splitCommand(`sh\n-c\necho "a b" && true`)).toEqual(["sh", "-c", `echo "a b" && true`]);
  });

  it("drops blank lines and the whitespace around an argument", () => {
    expect(splitCommand("  php \r\n\n artisan\n  \n")).toEqual(["php", "artisan"]);
  });

  it("round-trips with joinCommand", () => {
    expect(splitCommand(joinCommand(["php", "artisan", "migrate"]))).toEqual(["php", "artisan", "migrate"]);
  });
});

describe("Migrations action", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    sdk.can.mockReturnValue(true);
    // Draws a dialog's content on the page, and resolves with what closes it.
    sdk.openDialog.mockImplementation(
      (draw: (close: (result?: unknown) => void) => React.ReactNode) =>
        new Promise((resolve) => {
          render(draw(resolve));
        }),
    );
  });

  it("sets a stack's migration from one of its services and a command", async () => {
    plugin(null);
    await open();
    await userEvent.selectOptions(await screen.findByLabelText("Service"), "web");
    await userEvent.type(screen.getByLabelText("Command"), "php{Enter}artisan{Enter}migrate");
    expect(screen.queryByRole("button", { name: "Clear" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(mutations()).toEqual([["deploy-migrations.Set", "shop", "web", ["php", "artisan", "migrate"]]]));
    await waitFor(() => expect(sdk.toast).toHaveBeenCalledWith("Saved the migration for shop", { tone: "success" }));
  });

  it("shows the migration set and saves a change to it", async () => {
    plugin({ service: "api", command: ["php", "artisan", "migrate"] });
    await open();
    const command = await screen.findByLabelText("Command");
    expect((screen.getByLabelText("Service") as HTMLSelectElement).value).toBe("api");
    expect((command as HTMLTextAreaElement).value).toBe("php\nartisan\nmigrate");
    await userEvent.clear(command);
    await userEvent.type(command, "migrate");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(mutations()).toEqual([["deploy-migrations.Set", "shop", "api", ["migrate"]]]));
  });

  it("clears the migration", async () => {
    plugin({ service: "api", command: ["migrate"] });
    await open();
    await userEvent.click(await screen.findByRole("button", { name: "Clear" }));
    await waitFor(() => expect(mutations()).toEqual([["deploy-migrations.Clear", "shop"]]));
    expect(sdk.toast).toHaveBeenCalledWith("Cleared the migration for shop", { tone: "success" });
  });

  it("keeps a missing service visible until a replacement is explicitly chosen", async () => {
    plugin({ service: "worker", command: ["migrate"] });
    await open();
    const service = await screen.findByRole<HTMLSelectElement>("combobox", { description: /worker is unavailable/ });
    expect(service.value).toBe("worker");
    const save = screen.getByRole<HTMLButtonElement>("button", { name: "Save" });
    expect(save.disabled).toBe(true);
    await userEvent.selectOptions(service, "api");
    await userEvent.click(save);
    expect(mutations()).toEqual([["deploy-migrations.Set", "shop", "api", ["migrate"]]]);
  });

  it("cannot save without a command", async () => {
    plugin(null);
    await open();
    await userEvent.type(await screen.findByLabelText("Command"), "{Enter}  ");
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("shows why a save was refused and keeps the dialog open", async () => {
    sdk.call.mockImplementation((method: string) =>
      method === "deploy-migrations.Get"
        ? Promise.resolve({ services: ["api"], migration: null })
        : Promise.reject(new Error('the stack has no service "api"')),
    );
    await open();
    await userEvent.type(await screen.findByLabelText("Command"), "migrate");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText('the stack has no service "api"')).toBeTruthy();
    expect(sdk.toast).not.toHaveBeenCalled();
  });

  it("retries a failed read and respects a separate clear permission", async () => {
    plugin({ service: "api", command: ["migrate"] });
    sdk.can.mockImplementation((method) => method !== "deploy-migrations.Clear");
    sdk.call.mockRejectedValueOnce(new Error("Stack unavailable"));
    await open();
    expect((await screen.findByRole("alert")).textContent).toBe("Stack unavailable");
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect((await screen.findByLabelText<HTMLTextAreaElement>("Command")).value).toBe("migrate");
    expect(screen.queryByRole("button", { name: "Clear" })).toBeNull();
    expect(mutations()).toHaveLength(0);
  });

  it("prevents conflicting edits while a save is pending and restores the form on failure", async () => {
    plugin({ service: "api", command: ["migrate"] });
    await open();
    const save = await screen.findByRole<HTMLButtonElement>("button", { name: "Save" });
    const clear = screen.getByRole<HTMLButtonElement>("button", { name: "Clear" });
    const pending = deferred<void>();
    sdk.call.mockReturnValueOnce(pending.promise);
    await userEvent.click(save);
    expect(save.disabled).toBe(true);
    expect(clear.disabled).toBe(true);
    await userEvent.click(clear);
    expect(mutations()).toHaveLength(1);
    pending.reject(new Error("Save refused"));
    expect((await screen.findByRole("alert")).textContent).toBe("Save refused");
    expect(save.disabled).toBe(false);
    expect(clear.disabled).toBe(false);
  });

  it("is hidden from a role that may not save", () => {
    sdk.can.mockImplementation((method: string) => method !== "deploy-migrations.Set");
    render(<MigrationsAction stack={{ id: "shop", active: true }} />);
    expect(screen.queryByRole("button", { name: "Migrations" })).toBeNull();
  });
});
