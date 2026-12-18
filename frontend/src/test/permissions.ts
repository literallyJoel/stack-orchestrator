import { beforeEach, vi } from "vitest";
import * as host from "@/lib/host";

// Component tests run after sign-in. Default to an administrator in either
// build, and override individual permissions in tests of restricted roles.
export function asAdmin() {
  beforeEach(() => {
    const permission = vi.spyOn(host, "can").mockReturnValue(true);
    return () => permission.mockRestore();
  });
}
