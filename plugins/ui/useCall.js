import { useCallback, useEffect, useState } from "react";
import { call, useJobs } from "@stack-orchestrator/ui-sdk";

// Job output changes much more frequently than its effect on workspace state.
export function useJobsKey() {
  return JSON.stringify(useJobs().map(({ id, status }) => [id, status]));
}

export function useCall(method, ...args) {
  return useQuery(method, args);
}

// Changing the refresh key reloads the query while keeping its last result.
export function useQuery(method, args, refreshKey = "") {
  const [answer, setAnswer] = useState({});
  const [reloads, setReloads] = useState(0);
  const revision = `${reloads}/${refreshKey}`;
  const reload = useCallback(() => setReloads((n) => n + 1), []);
  const query = JSON.stringify([method, ...args]);
  useEffect(() => {
    if (!method) return;
    let active = true;
    const [, ...params] = JSON.parse(query);
    call(method, ...params).then(
      (data) => active && setAnswer({ query, revision, data }),
      (e) => active && setAnswer((old) => ({
        query, revision, error: e.message, data: old.query === query ? old.data : undefined,
      })),
    );
    return () => { active = false; };
  }, [query, method, revision]);
  const current = answer.query === query ? answer : {};
  return { data: current.data, error: current.error, loading: !!method && current.revision !== revision, reload };
}
