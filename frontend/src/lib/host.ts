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

// What the desktop host supports. The UI reads these instead of checking the host.
export const capabilities = {
  editor: true,
  terminal: true,
  keychain: true,
  transports: true,
  nativeMenus: true,
};
