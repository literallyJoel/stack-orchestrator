import type { Container } from "./api";

type StackState = "not-started" | "stopped" | "partial" | "running";

type StackSummary = {
  state: StackState;
  label: string;
  running: number;
  total: number;
};

export function summariseStack(services: string[], containers: Container[]): StackSummary {
  const total = services.length;
  const running = services.filter((s) => containers.some((c) => c.service === s && c.state === "running")).length;

  if (containers.length === 0) {
    return { state: "not-started", label: "Not started", running, total };
  }
  if (running === 0) {
    return { state: "stopped", label: "Stopped", running, total };
  }
  if (running < total) {
    return { state: "partial", label: `${running} of ${total} running`, running, total };
  }
  return { state: "running", label: "Running", running, total };
}

/**
 * The profiles to offer for a stack: those its files define, then any saved on
 * the stack that the files no longer define, so they can be switched off rather
 * than silently dropped.
 */
export function offeredProfiles(available: string[], saved: string[]): string[] {
  return [...available, ...saved.filter((p) => !available.includes(p))];
}
