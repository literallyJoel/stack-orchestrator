// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { connectionApi, type ConnectionState } from "@/lib/api";
import { emit } from "@/test/events";
import { useServerConnection } from "./serverConnection";

const capabilities = vi.hoisted(() => ({ transports: false }));
vi.mock("@/lib/host", async () => ({ ...await import("@/test/events"), capabilities }));
vi.mock("@/lib/api", () => ({ connectionApi: { state: vi.fn(() => new Promise(() => undefined)) } }));

test("without transports, is connected to the server that serves the app", () => {
  capabilities.transports = false;
  vi.mocked(connectionApi.state).mockClear();
  const { result } = renderHook(() => useServerConnection());
  expect(result.current.state).toMatchObject({ status: "connected", target: { transport: "local" } });
  expect(connectionApi.state).not.toHaveBeenCalled();
});

test("keeps recovery controls available across retries until the target changes or connects", () => {
  capabilities.transports = true;
  const { result } = renderHook(() => useServerConnection());
  const update = (id: string, status: string) => act(() => {
    emit("connection:changed", { target: { id, transport: "ssh" }, label: id, local: false, status,
      error: status === "disconnected" ? "Unreachable" : undefined } satisfies ConnectionState);
  });
  update("one", "disconnected");
  update("one", "connecting");
  expect(result.current.state?.error).toBe("Unreachable");
  update("two", "connecting");
  expect(result.current.state?.error).toBeUndefined();
  update("two", "disconnected");
  update("two", "connected");
  expect(result.current.state?.status).toBe("connected");
});
