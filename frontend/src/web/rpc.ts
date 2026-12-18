// The browser's connection to the server: JSON-RPC 2.0 over one WebSocket,
// carrying calls and the server's events, as internal/rpc does over a stream.

// A binding as the browser makes it: the same arguments and result, as a plain promise.
export type Remote<F extends (...args: any[]) => PromiseLike<unknown>> =
  (...args: Parameters<F>) => Promise<Awaited<ReturnType<F>>>;

export type ServerEvent = { name: string; data: any };

type Message = {
  id?: number;
  method?: string;
  params?: ServerEvent;
  result?: unknown;
  error?: { message: string };
};

const disconnected: ServerEvent = { name: "connection:lost", data: null };

/**
 * Connects to the server at url when first used. Once the socket closes,
 * every call fails; the page has to be loaded again, or callAfresh used.
 */
export function rpcClient(url: string, onAccessChanged?: () => void) {
  let socket: WebSocket | undefined;
  let lost: Error | undefined;
  let lastId = 0;
  const pending = new Map<number, { resolve: (value: any) => void; reject: (error: Error) => void }>();
  const listeners = new Map<string, Set<(event: ServerEvent) => void>>();

  function receive(message: Message) {
    if (message.method === "event" && message.params) {
      listeners.get(message.params.name)?.forEach((listener) => listener(message.params!));
      return;
    }
    // Anything else that is not a reply, such as a hello, is not for the UI.
    const call = message.id === undefined ? undefined : pending.get(message.id);
    if (!call) return;
    pending.delete(message.id!);
    if (message.error) call.reject(Object.assign(new Error(message.error.message), { cause: message.error }));
    else call.resolve(message.result);
  }

  function open() {
    if (socket) return socket;
    socket = new WebSocket(url);
    socket.addEventListener("message", (event) => receive(JSON.parse(event.data)));
    socket.addEventListener("close", (event) => {
      lost = new Error("Lost the connection to the server");
      pending.forEach((call) => call.reject(lost!));
      pending.clear();
      // The Web plugin reports a change to this browser's access with 4003.
      if (event.code === 4003) onAccessChanged?.();
      else listeners.get(disconnected.name)?.forEach((listener) => listener(disconnected));
    });
    return socket;
  }

  function call(method: string, params: unknown[]): Promise<any> {
    return new Promise((resolve, reject) => {
      if (lost) return reject(lost);
      const id = ++lastId;
      const data = JSON.stringify({ jsonrpc: "2.0", id, method, params });
      const ws = open();
      pending.set(id, { resolve, reject });
      const send = () => {
        try {
          ws.send(data);
        } catch (error) {
          pending.delete(id);
          reject(error);
        }
      };
      if (ws.readyState === WebSocket.OPEN) send();
      else ws.addEventListener("open", send, { once: true });
    });
  }

  function onEvent(name: string, listener: (event: ServerEvent) => void) {
    open();
    if (lost && name === disconnected.name) listener(disconnected);
    if (!listeners.has(name)) listeners.set(name, new Set());
    listeners.get(name)!.add(listener);
    return () => { listeners.get(name)?.delete(listener); };
  }

  return { call, onEvent, close: () => socket?.close() };
}

const url = new URL("/rpc", location.href).href.replace(/^http/, "ws");

export const { call, onEvent } = rpcClient(url, () => location.reload());

/** Calls method on a new connection of its own, for when the page's connection is lost, as when the server restarts. */
export async function callAfresh(method: string, params: unknown[] = []) {
  const client = rpcClient(url);
  try {
    return await client.call(method, params);
  } finally {
    client.close();
  }
}

/** Stands in for a method only the desktop app has. */
export const unavailable = () => Promise.reject(new Error("Not available in the browser"));
