// @vitest-environment jsdom
import { act, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { deferred } from "@/test/events";

const permissions = vi.hoisted(() => vi.fn());
vi.mock("@/lib/host", () => ({ kind: "web", loadPermissions: permissions }));
vi.mock("./lib/theme", () => ({ initializeTheme: vi.fn() }));
vi.mock("./App", () => ({ default: () => <main>Workspace</main> }));

it("shows connection progress but keeps the workspace hidden until permissions arrive", async () => {
  document.body.innerHTML = '<div id="root"></div>';
  const loading = deferred<void>();
  permissions.mockReturnValue(loading.promise);
  await act(async () => { await import("./main"); });
  expect(screen.getByRole("status").textContent).toMatch(/Connecting/);
  expect(screen.queryByRole("main")).toBeNull();

  await act(async () => loading.resolve());
  expect(screen.getByRole("main").textContent).toBe("Workspace");
  expect(screen.queryByRole("status")).toBeNull();
});
