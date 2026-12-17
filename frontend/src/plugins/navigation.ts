// The SDK's navigate opens a screen through whichever component registered
// here, the workspace's tabs. A page that has no workspace around it, such as
// the dashboard alone, registers nothing, and navigate then does nothing.
import { useSyncExternalStore } from "react";

/** A plugin's page, "<plugin id>.<placement id>", or one of the app's own screens: stack, checks, overlays, repos or jobs. */
export type Destination = { page: string; params?: Record<string, string> };

let open: ((to: Destination) => void) | undefined;
const listeners = new Set<() => void>();

/** Makes navigate call fn until the returned function is called. */
export function handleNavigation(fn: (to: Destination) => void) {
  open = fn;
  listeners.forEach((listener) => listener());
  return () => {
    if (open === fn) {
      open = undefined;
      listeners.forEach((listener) => listener());
    }
  };
}

export function navigate(to: Destination) {
  open?.(to);
}

/** Whether navigate goes anywhere here, so a card can leave out a link it could not follow. */
export function useCanNavigate(): boolean {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => open !== undefined,
  );
}
