// lib/host for the web build: the browser stands in for the Wails runtime.
import type * as desktop from "@/lib/host";
import { call, onEvent as onServerEvent } from "./rpc";

// Events come from the server over the web client's socket.
export const onEvent: (...args: Parameters<typeof desktop.onEvent>) => () => void = onServerEvent;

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
};

// The methods the signed-in user's role allows, as patterns of the server's
// allow lists, which use only `*` as a wildcard.
let allowed: RegExp[] = [];

export async function loadPermissions() {
  const patterns: string[] = await call("ServerService.Permissions", []);
  allowed = patterns.map((pattern) => new RegExp(`^${pattern.split("*").map(escapeRegExp).join(".*")}$`));
}

export const can: typeof desktop.can = (method) => allowed.some((pattern) => pattern.test(method));

const escapeRegExp = (text: string) => text.replace(/[.+?^${}()|[\]\\]/g, "\\$&");
