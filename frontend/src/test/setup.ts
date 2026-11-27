import { afterEach } from "vitest";
import { cleanup } from "@testing-library/react";

// jsdom has no pointer events, which the base-ui components construct on click
// and sonner's toasts capture.
if (typeof window !== "undefined") {
  globalThis.PointerEvent ??= MouseEvent as unknown as typeof PointerEvent;
  Element.prototype.setPointerCapture ??= () => undefined;
}

afterEach(cleanup);
