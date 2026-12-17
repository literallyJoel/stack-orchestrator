// @vitest-environment jsdom
import { renderHook } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { connectionApi } from "@/lib/api";
import { useServerConnection } from "./serverConnection";

vi.mock("@/lib/host", () => ({ onEvent: vi.fn(), capabilities: { transports: false } }));
vi.mock("@/lib/api", () => ({ connectionApi: { state: vi.fn() } }));

test("without transports, is connected to the server that serves the app", () => {
  const { result } = renderHook(() => useServerConnection());
  expect(result.current.state).toMatchObject({ status: "connected", target: { transport: "local" } });
  expect(connectionApi.state).not.toHaveBeenCalled();
});
