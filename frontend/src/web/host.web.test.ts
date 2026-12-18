import { expect, it, vi } from "vitest";

const call = vi.hoisted(() => vi.fn());
vi.mock("./rpc", () => ({ call, callAfresh: vi.fn(), onEvent: vi.fn() }));

import { can, loadPermissions } from "./host.web";

it("allows what the server's permissions name, and nothing before they load", async () => {
  expect(can("JobService.List")).toBe(false);

  call.mockResolvedValue(["JobService.List", "StackService.*", "deploy.*"]);
  await loadPermissions();

  expect(call).toHaveBeenCalledWith("ServerService.Permissions", []);
  expect(can("JobService.List")).toBe(true);
  expect(can("StackService.Up")).toBe(true);
  expect(can("deploy.Rollout")).toBe(true);
  expect(can("JobService.Cancel")).toBe(false);
  expect(can("deployer.Rollout")).toBe(false);
  expect(can("JobServiceXList")).toBe(false); // the dot in a pattern is not a wildcard
});
