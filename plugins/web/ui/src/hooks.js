import { useEffect, useState } from "react";
import { call, can, usePluginAvailable } from "@stack-orchestrator/ui-sdk";
import { useJobsKey } from "@stack-orchestrator/plugin-ui/useCall.js";

/** The current time, renewed every `everyMs`, so "5 min ago" keeps counting. */
export function useNow(everyMs = 30_000) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), everyMs);
    return () => clearInterval(timer);
  }, [everyMs]);
  return now;
}

/**
 * Whether `value` is still missing after `afterMs`. The SDK's hooks keep their
 * last value and say nothing of a failure, so a value that never comes is how
 * a card knows the server is not answering.
 */
export function useUnanswered(value, afterMs = 15_000) {
  const [late, setLate] = useState(false);
  const missing = value === undefined;
  useEffect(() => {
    if (!missing) {
      setLate(false);
      return undefined;
    }
    const timer = setTimeout(() => setLate(true), afterMs);
    return () => clearTimeout(timer);
  }, [missing, afterMs]);
  return missing && late;
}

/**
 * What the deploy plugin says the stack runs now: `{ commits, ref }` of its
 * current rollout, `null` when it has rolled nothing out, and `undefined` while
 * unknown or when the plugin is off or not allowed here (no deploy plugin means
 * no comparison, not an error). Refresh with the deployment card on job changes
 * and every 30 seconds while the page is shown.
 */
export function useDeployed(stackId) {
  const jobs = useJobsKey();
  const available = usePluginAvailable("deploy");
  const allowed = available && !!stackId && can("deploy.Status");
  const [reading, setReading] = useState();
  useEffect(() => {
    if (!allowed) return undefined;
    let live = true;
    let inFlight = false;
    const load = () => {
      if (inFlight || document.visibilityState === "hidden") return;
      inFlight = true;
      call("deploy.Status", stackId).then(
        (status) => {
          const current = status?.current;
          const value = current ? { commits: current.commits ?? {}, ref: current.ref ?? "" } : null;
          if (live) setReading({ stackId, value });
        },
        () => live && setReading(undefined),
      ).finally(() => { inFlight = false; });
    };
    load();
    const timer = setInterval(load, 30_000);
    document.addEventListener("visibilitychange", load);
    return () => {
      live = false;
      clearInterval(timer);
      document.removeEventListener("visibilitychange", load);
    };
  }, [allowed, stackId, jobs]);
  return allowed && reading?.stackId === stackId ? reading?.value : undefined;
}
