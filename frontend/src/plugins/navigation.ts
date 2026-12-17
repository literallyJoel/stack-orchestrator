// The SDK's navigate opens a page placement through whichever screen
// registered here, the workspace's tabs.

export type Destination = { page: string; params?: Record<string, string> };

let open: ((to: Destination) => void) | undefined;

/** Makes navigate call fn until the returned function is called. */
export function handleNavigation(fn: (to: Destination) => void) {
  open = fn;
  return () => {
    if (open === fn) open = undefined;
  };
}

export function navigate(to: Destination) {
  open?.(to);
}
