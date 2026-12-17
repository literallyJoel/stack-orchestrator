import { useEffect, useState } from "react";
import { onEvent } from "@stack-orchestrator/ui-sdk";
import { useJobsKey, useQuery } from "@stack-orchestrator/plugin-ui/useCall.js";

/**
 * Loads a deploy method's result, and again whenever a job starts or ends, as
 * a rollout's does, or reload is called. data is kept while it reloads.
 */
export function useDeploy(method, ...args) {
  return useQuery(method, args, useJobsKey());
}

/**
 * The swap phases the stack's rollout in the job has reached, in the order
 * they came, each with the answer of the gates there (docs/deploy-phase.md).
 */
export function usePhases(stack, job) {
  const [phases, setPhases] = useState([]);
  useEffect(() => {
    setPhases([]);
    return onEvent("deploy.phase", (e) => {
      if (e.stack !== stack || e.job !== job) return;
      setPhases((current) => {
        const i = current.findIndex((p) => p.service === e.service && p.point === e.point);
        return i < 0 ? [...current, e] : current.with(i, e);
      });
    });
  }, [stack, job]);
  return phases;
}
