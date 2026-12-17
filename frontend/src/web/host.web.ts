// lib/host for the web build: the browser stands in for the Wails runtime.
import type * as desktop from "@/lib/host";
import { call, callAfresh as callServerAfresh, onEvent as onServerEvent } from "./rpc";

// Events come from the server over the web client's socket.
export const onEvent: (...args: Parameters<typeof desktop.onEvent>) => () => void = onServerEvent;

export const callAfresh: typeof desktop.callAfresh = callServerAfresh;

export async function openURL(url: string) {
  window.open(url, "_blank", "noopener");
}

export function copyText(text: string) {
  return navigator.clipboard.writeText(text);
}

export const kind: typeof desktop.kind = "web";

// A browser has none of the desktop's capabilities.
export const capabilities: typeof desktop.capabilities = {
  editor: false,
  terminal: false,
  keychain: false,
  transports: false,
  nativeMenus: false,
  updates: false,
};

// The methods the signed-in user's role allows, as patterns of the server's
// allow lists, which use only `*` as a wildcard.
let allowed: RegExp[] = [];

export async function loadPermissions() {
  // Whether this is the dashboard alone is the interface's concern only: the
  // web plugin and the server refuse every other call themselves.
  const [patterns] = await Promise.all([
    call("ServerService.Permissions", []).catch(() => null) as Promise<string[] | null>,
    loadAccess(),
  ]);
  if (!patterns) {
    allowed = [];
    accessFailure ??= "unknown";
    return;
  }
  allowed = patterns.map((pattern) => new RegExp(`^${pattern.split("*").map(escapeRegExp).join(".*")}$`));
}

let dashboardMode = false;
export type AccessProblem = desktop.AccessProblem;
let accessFailure: AccessProblem | undefined;

// What the browser may see. Not knowing shows an error page instead of
// guessing: the full app would only fail call by call, and the dashboard
// might be all the server allows.
async function loadAccess() {
  try {
    const response = await fetch(new URL("/access.json", location.href));
    if (response.status === 401 || response.status === 403) {
      accessFailure = "refused";
      return;
    }
    const body = response.ok ? await response.json() : undefined;
    if (typeof body?.dashboardOnly !== "boolean") throw new Error(`access.json answered ${response.status}`);
    dashboardMode = body.dashboardOnly;
    accessFailure = undefined;
  } catch {
    dashboardMode = false;
    accessFailure = "unknown";
  }
}

export const dashboardOnly: typeof desktop.dashboardOnly = () => dashboardMode;
export const accessProblem: typeof desktop.accessProblem = () => accessFailure;

export const can: typeof desktop.can = (method) => allowed.some((pattern) => pattern.test(method));

const escapeRegExp = (text: string) => text.replace(/[.+?^${}()|[\]\\]/g, "\\$&");
