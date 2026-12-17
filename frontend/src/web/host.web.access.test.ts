import { afterEach, expect, it, vi } from "vitest";

const call = vi.hoisted(() => vi.fn());
vi.mock("./rpc", () => ({ call, callAfresh: vi.fn(), onEvent: vi.fn() }));

import { accessProblem, can, dashboardOnly, loadPermissions } from "./host.web";

afterEach(() => vi.unstubAllGlobals());

function serve(body: unknown, ok = true) {
  vi.stubGlobal("location", { href: "https://dash.example/" });
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok, status: ok ? 200 : 500, json: async () => body }));
}

it("learns from the web plugin whether it is to show only the dashboard", async () => {
  call.mockResolvedValue(["JobService.List"]);
  expect(dashboardOnly()).toBe(false);

  serve({ dashboardOnly: true });
  await loadPermissions();
  expect(fetch).toHaveBeenCalledWith(new URL("https://dash.example/access.json"));
  expect(dashboardOnly()).toBe(true);

  serve({ dashboardOnly: false });
  await loadPermissions();
  expect(dashboardOnly()).toBe(false);
});

it("offers recovery if the socket fails even when the page and access metadata load", async () => {
  serve({ dashboardOnly: false });
  call.mockResolvedValueOnce(["*"]);
  await loadPermissions();
  expect(can("StackService.Up")).toBe(true);

  call.mockRejectedValueOnce(new Error("disconnected"));
  await loadPermissions();
  expect(can("StackService.Up")).toBe(false);
  expect(accessProblem()).toBe("unknown");
});

it("reports a problem instead of guessing when the mode cannot be read, and still loads permissions", async () => {
  call.mockResolvedValue(["JobService.List"]);
  serve({ dashboardOnly: true });
  await loadPermissions();
  expect(accessProblem()).toBeUndefined();

  vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("offline")));
  await loadPermissions();
  expect(dashboardOnly()).toBe(false);
  expect(accessProblem()).toBe("unknown");

  serve({}, false);
  await loadPermissions();
  expect(accessProblem()).toBe("unknown");

  serve({ unexpected: true });
  await loadPermissions();
  expect(accessProblem()).toBe("unknown");

  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 403, json: async () => ({}) }));
  await loadPermissions();
  expect(accessProblem()).toBe("refused");

  serve({ dashboardOnly: false });
  await loadPermissions();
  expect(accessProblem()).toBeUndefined();
  expect(call).toHaveBeenCalled();
});
