import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { call, useJobs } from "@stack-orchestrator/ui-sdk";

// Every placement shares one handoff.Overview, since listing the agents runs
// each of them. It loads again when a job ends or the settings change, as the
// app's own panels reload.
let saves = 0;
let latest = { key: "", overview: null };
const listeners = new Set();

function subscribe(listener) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
    // The next mount may belong to a different server.
    if (listeners.size === 0) latest = { key: "", overview: null };
  };
}

/** Makes every placement load the overview again, after a settings change. */
export function overviewChanged() {
  saves += 1;
  listeners.forEach((listener) => listener());
}

/** The handoff overview: data, kept while it reloads, or error. */
export function useOverview() {
  const ended = useJobs().filter((job) => job.status !== "running").map((job) => job.id);
  const key = `${JSON.stringify(ended)}/${useSyncExternalStore(subscribe, () => saves)}`;
  const [state, setState] = useState({});
  useEffect(() => {
    if (latest.key !== key) latest = { key, overview: call("handoff.Overview") };
    let active = true;
    latest.overview.then(
      (data) => active && setState({ data, key }),
      (e) => active && setState((s) => ({ ...s, error: e.message, key })),
    );
    return () => {
      active = false;
    };
  }, [key]);
  return { ...state, loading: state.key !== key };
}

/**
 * Starts handoffs and follows the latest one's job. start resolves to the job,
 * or rejects with why it did not start; follow follows a job started elsewhere.
 * error is why the latest did not start, or why its job failed.
 */
export function useHandoffJob() {
  const [launch, setLaunch] = useState({}); // {starting}, {jobId} or {error}
  const pending = useRef(false);
  const job = useJobs().find((entry) => entry.id === launch.jobId);

  const start = useCallback(async (request) => {
    if (pending.current) return undefined;
    pending.current = true;
    setLaunch({ starting: true });
    try {
      const info = await call("handoff.Start", request);
      setLaunch({ jobId: info.id });
      return info;
    } catch (e) {
      setLaunch({ error: e.message });
      throw e;
    } finally {
      pending.current = false;
    }
  }, []);
  const follow = useCallback((jobId) => setLaunch({ jobId }), []);

  return {
    start,
    follow,
    starting: !!launch.starting,
    running: !!launch.starting || (!!launch.jobId && (!job || job.status === "running")),
    error: launch.error ?? (job?.status === "failed" ? job.error || "The handoff failed. Its log is in the Jobs tab." : null),
  };
}
