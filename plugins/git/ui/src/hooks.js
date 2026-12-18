import { useEffect, useState, useSyncExternalStore } from "react";
import { call, useJobs, useWatchJob } from "@stack-orchestrator/ui-sdk";
import { useJobsKey } from "@stack-orchestrator/plugin-ui/useCall.js";

// The board, cards and badges may be mounted together. Share a live answer
// only for as long as the current server has a reader.
function sharedRead(method, observe) {
  const listeners = new Set();
  let answer = {};
  let pending;
  let stop;

  function refresh() {
    if (!listeners.size) return;
    const request = call(method);
    pending = request;
    function publish(next) {
      if (pending !== request) return;
      answer = next;
      listeners.forEach((listener) => listener());
    }
    return request.then(
      (data) => publish({ data }),
      (e) => publish({ data: answer.data, error: e.message }),
    );
  }

  function subscribe(listener) {
    listeners.add(listener);
    if (listeners.size === 1) stop = observe(refresh);
    return () => {
      listeners.delete(listener);
      if (listeners.size) return;
      stop();
      pending = undefined;
      answer = {};
    };
  }

  return { subscribe, refresh, read: () => answer };
}

let requestedJobs;
const overview = sharedRead("git.Overview", () => function reset() {
  requestedJobs = undefined;
});

export function useOverview() {
  const jobs = useJobsKey();
  const answer = useSyncExternalStore(overview.subscribe, overview.read);
  useEffect(() => {
    if (jobs === requestedJobs) return;
    requestedJobs = jobs;
    overview.refresh();
  }, [jobs]);
  return { ...answer, reload: overview.refresh };
}

/**
 * Starts a job with a git method, whose arguments start() takes, shows a toast
 * when it ends, and reports whether it is still running.
 */
export function useStartJob(method, notice) {
  const watchJob = useWatchJob();
  const jobs = useJobs();
  const [id, setId] = useState(null);
  const [starting, setStarting] = useState(false);
  const [error, setError] = useState("");
  const start = async (...args) => {
    setStarting(true);
    setError("");
    try {
      const job = await call(method, ...args);
      setId(job.id);
      watchJob(job.id, notice);
    } catch (e) {
      setError(e.message);
    } finally {
      setStarting(false);
    }
  };
  const busy = starting || jobs.some((job) => job.id === id && job.status === "running");
  return { start, busy, error };
}

// The server caches forge results for one minute to respect API rate limits.
const pulls = sharedRead("git.PullRequests", (refresh) => {
  function whenVisible() {
    if (document.visibilityState !== "hidden") refresh();
  }
  whenVisible();
  const timer = setInterval(whenVisible, 120_000);
  document.addEventListener("visibilitychange", whenVisible);
  return () => {
    clearInterval(timer);
    document.removeEventListener("visibilitychange", whenVisible);
  };
});

export const refreshPullRequests = pulls.refresh;

export function usePullRequests() {
  const result = useSyncExternalStore(pulls.subscribe, pulls.read);
  // A failed refresh can mean the user no longer has access to the old list.
  return result.error ? { error: result.error } : result;
}

export function useDebounced(value, delay = 400) {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), delay);
    return () => clearTimeout(timer);
  }, [value, delay]);
  return settled;
}
