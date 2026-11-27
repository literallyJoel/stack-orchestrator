import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("sonner", () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() },
}));

import type { JobInfo } from "./api";
import { toast } from "sonner";
import { createJobNotifications } from "./jobToasts";

const job = (id: string, status: JobInfo["status"], error = ""): JobInfo => ({
  id, status, error, title: id, startedAt: "", endedAt: "",
});

describe("job notifications", () => {
  let notifications: ReturnType<typeof createJobNotifications>;
  beforeEach(() => {
    vi.clearAllMocks();
    notifications = createJobNotifications();
  });

  it("reports a watched job once, when it succeeds", () => {
    notifications.watchJob("a", { title: "Commit with T3", description: "repo" });
    notifications.update([job("a", "running")]);
    expect(toast.success).not.toHaveBeenCalled();
    notifications.update([job("a", "succeeded")]);
    notifications.update([job("a", "succeeded")]);
    expect(toast.success).toHaveBeenCalledTimes(1);
  });

  it("reports a failure with the job's reason", () => {
    notifications.watchJob("b", { title: "Merge with T3", description: "repo" });
    notifications.update([job("b", "failed", "every model failed: x")]);
    expect(toast.error).toHaveBeenCalledWith("Merge with T3 stopped", expect.objectContaining({ description: "every model failed: x" }));
  });

  it("reports jobs that finished before the start request returned", () => {
    notifications.update([job("fast", "succeeded")]);
    notifications.watchJob("fast", { title: "Build", description: "repo" });
    expect(toast.success).toHaveBeenCalledWith("Build finished", expect.anything());
  });

  it("ignores jobs nobody watches", () => {
    notifications.update([job("other", "failed", "boom")]);
    expect(toast.error).not.toHaveBeenCalled();
  });
});
