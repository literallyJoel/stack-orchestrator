// The only module that talks to the Wails runtime. Everything else goes
// through these wrappers, so the host the UI runs in can change in one place.
import { Browser, Clipboard, Events } from "@wailsio/runtime";

type Listener = Parameters<typeof Events.On>[1];

export function onEvent(name: string, listener: Listener) {
  return Events.On(name, listener);
}

export function openURL(url: string) {
  return Browser.OpenURL(url);
}

export function copyText(text: string) {
  return Clipboard.SetText(text);
}

export const kind: "desktop" | "web" = "desktop";

// The desktop's user may call every method. The browser's may not (host.web.ts).
export const can = (_method: string) => true;
export async function loadPermissions() {}

// Whether the web plugin serves only the dashboard to browsers. The desktop
// app talks to the server directly and always has everything (host.web.ts).
export const dashboardOnly = (): boolean => false;

/** Why a browser could not learn what it may see: refused (it has no role), or unknown. */
export type AccessProblem = "refused" | "unknown";
export const accessProblem = (): AccessProblem | undefined => undefined;

// What the desktop host supports. The UI reads these instead of checking the host.
export const capabilities = {
  editor: true,
  terminal: true,
  keychain: true,
  transports: true,
  nativeMenus: true,
};
