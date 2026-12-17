// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { rpcClient } from "./rpc";

// Stands in for the browser's WebSocket; the test plays the server.
class FakeSocket extends EventTarget {
  static OPEN = 1;
  static last: FakeSocket;
  readyState = 0;
  sent: unknown[] = [];

  constructor(readonly url: string) {
    super();
    FakeSocket.last = this;
  }

  send(data: string) {
    this.sent.push(JSON.parse(data));
  }

  open() {
    this.readyState = FakeSocket.OPEN;
    this.dispatchEvent(new Event("open"));
  }

  receive(message: object) {
    this.dispatchEvent(new MessageEvent("message", { data: JSON.stringify(message) }));
  }

  close(code = 1000) {
    this.dispatchEvent(new CloseEvent("close", { code }));
  }
}

beforeEach(() => vi.stubGlobal("WebSocket", FakeSocket));
afterEach(() => vi.unstubAllGlobals());

describe("rpcClient", () => {
  it("sends calls once the socket opens and matches each reply to its call", async () => {
    const { call } = rpcClient("ws://server/rpc");
    const first = call("JobService.Output", ["job-1"]);
    const second = call("JobService.List", []);
    const socket = FakeSocket.last;
    expect(socket.sent).toEqual([]);

    socket.open();
    expect(socket.sent).toEqual([
      { jsonrpc: "2.0", id: 1, method: "JobService.Output", params: ["job-1"] },
      { jsonrpc: "2.0", id: 2, method: "JobService.List", params: [] },
    ]);
    socket.receive({ jsonrpc: "2.0", method: "hello", params: { protocol: 1 } });
    socket.receive({ jsonrpc: "2.0", id: 2, result: [] });
    socket.receive({ jsonrpc: "2.0", id: 1, error: { code: 1, message: "no job job-1" } });

    await expect(second).resolves.toEqual([]);
    await expect(first).rejects.toMatchObject({ message: "no job job-1", cause: { code: 1 } });
  });

  it("passes the server's events to the listeners for their name", () => {
    const { onEvent } = rpcClient("ws://server/rpc");
    const updates = vi.fn();
    const off = onEvent("job:update", updates);
    onEvent("config:changed", () => { throw new Error("wrong event"); });
    const socket = FakeSocket.last;
    socket.open();

    socket.receive({ jsonrpc: "2.0", method: "event", params: { name: "job:update", data: { id: "job-1" } } });
    off();
    socket.receive({ jsonrpc: "2.0", method: "event", params: { name: "job:update", data: { id: "job-2" } } });

    expect(updates).toHaveBeenCalledOnce();
    expect(updates).toHaveBeenCalledWith({ name: "job:update", data: { id: "job-1" } });
  });

  it("fails waiting and later calls once the socket closes", async () => {
    const { call, onEvent } = rpcClient("ws://server/rpc");
    const lost = vi.fn();
    onEvent("connection:lost", lost);
    const waiting = call("JobService.List", []);
    FakeSocket.last.close();

    expect(lost).toHaveBeenCalledOnce();
    const late = vi.fn();
    onEvent("connection:lost", late);
    expect(late).toHaveBeenCalledOnce();
    await expect(waiting).rejects.toThrow("Lost the connection to the server");
    await expect(call("JobService.List", [])).rejects.toThrow("Lost the connection to the server");
  });

  it("refreshes permissions on a change of access but not on a routine disconnect", async () => {
    const refresh = vi.fn();
    for (const code of [1000, 1006, 4003]) {
      const request = rpcClient("ws://server/rpc", refresh).call("JobService.List", []);
      FakeSocket.last.close(code);
      await expect(request).rejects.toThrow("Lost the connection");
      expect(refresh).toHaveBeenCalledTimes(code === 4003 ? 1 : 0);
    }
  });
});

describe("generated services", () => {
  beforeEach(() => { vi.resetModules(); });

  it("call the server's methods over a socket at /rpc on the page's host", async () => {
    const Stacks = await import("./services/stackservice");
    const done = Stacks.SetProfiles("dev", ["web"]);
    const socket = FakeSocket.last;
    expect(socket.url).toBe(`ws://${location.host}/rpc`);

    socket.open();
    expect(socket.sent).toEqual([{ jsonrpc: "2.0", id: 1, method: "StackService.SetProfiles", params: ["dev", ["web"]] }]);
    socket.receive({ jsonrpc: "2.0", id: 1 });
    await expect(done).resolves.toBeUndefined();
  });

  it("call a plugin's method by its own name, which the server routes to the plugin", async () => {
    const Plugins = await import("./services/pluginservice");
    const done = Plugins.Call("mcp.SetConfirmation", ["stack_up", true]);
    const socket = FakeSocket.last;
    socket.open();
    const request = socket.sent[0] as { id: number };
    expect(request).toMatchObject({ method: "mcp.SetConfirmation", params: ["stack_up", true] });
    socket.receive({ jsonrpc: "2.0", id: request.id });
    await expect(done).resolves.toBeUndefined();
  });

  it("fail the desktop app's own services", async () => {
    const Connection = await import("./services/connectionservice");
    await expect(Connection.State()).rejects.toThrow("Not available in the browser");
  });
});
