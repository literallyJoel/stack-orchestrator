import { describe, expect, it } from "vitest";
import type { Container } from "./api";
import { summariseStack } from "./stackSummary";

const c = (service: string, state: string): Container => ({
  name: `proj-${service}-1`,
  service,
  state,
  status: state,
});

describe("summariseStack", () => {
  const services = ["web", "db"];

  it("is not started when no containers exist", () => {
    expect(summariseStack(services, []).state).toBe("not-started");
  });

  it("is stopped when containers exist but none run", () => {
    expect(summariseStack(services, [c("web", "exited"), c("db", "exited")]).state).toBe("stopped");
  });

  it("reports partial running as a count", () => {
    const s = summariseStack(services, [c("web", "running"), c("db", "exited")]);
    expect(s).toMatchObject({ state: "partial", label: "1 of 2 running", running: 1, total: 2 });
  });

  it("is running when every service runs", () => {
    expect(summariseStack(services, [c("web", "running"), c("db", "running")]).state).toBe("running");
  });

  it("ignores containers for services the stack does not define", () => {
    expect(summariseStack(services, [c("old", "running")]).running).toBe(0);
  });
});
