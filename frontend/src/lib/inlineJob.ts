import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import { api, type JobInfo } from "@/lib/api";
import { errorMessage } from "@/lib/format";

export const JobsContext = createContext<JobInfo[]>([]);

export type LaunchJob = (start: () => Promise<JobInfo>) => Promise<JobInfo | undefined>;

type Launch =
  | { starting: true }
  | { jobId: string }
  | { error: string };

export function useInlineJob() {
  const jobs = useContext(JobsContext);
  const [launch, setLaunch] = useState<Launch | null>(null);
  const active = useRef<Launch | null>(null);
  const jobId = launch && "jobId" in launch ? launch.jobId : null;
  const job = jobs.find((entry) => entry.id === jobId);
  const starting = Boolean(launch && "starting" in launch);
  const running = starting || (jobId !== null && (!job || job.status === "running"));

  useLayoutEffect(() => {
    if (job && job.status !== "running" && active.current === launch) active.current = null;
  }, [job, launch]);

  const run: LaunchJob = useCallback(async (start) => {
    if (active.current) return;
    const pending = { starting: true } as const;
    active.current = pending;
    setLaunch(pending);
    try {
      const info = await start();
      if (active.current !== pending) return;
      active.current = { jobId: info.id };
      setLaunch(active.current);
      return info;
    } catch (e) {
      if (active.current === pending) {
        active.current = null;
        setLaunch({ error: errorMessage(e) });
      }
    }
  }, []);

  return {
    run,
    reset: () => { active.current = null; setLaunch(null); },
    starting,
    jobId,
    running,
    finished: jobId !== null && !running,
    succeeded: job?.status === "succeeded",
    error: launch && "error" in launch ? launch.error
      : job?.status === "failed" ? job.error || "The job failed. See the Jobs tab for its log." : null,
  };
}

export function useJobOutput(jobId: string | null | undefined, running: boolean): string[] {
  const [output, setOutput] = useState<{ jobId: string; lines: string[] } | null>(null);
  useEffect(() => {
    if (!jobId) return;
    let active = true;
    let requested = 0;
    let displayed = 0;
    const load = async () => {
      const version = ++requested;
      try {
        const lines = await api.jobOutput(jobId);
        if (active && version > displayed) {
          displayed = version;
          setOutput({ jobId, lines });
        }
      } catch (error) {
        console.error(error);
      }
    };
    const off = Events.On("job:output", (ev) => ev.data.id === jobId && void load());
    void load();
    return () => {
      active = false;
      off();
    };
  }, [jobId, running]);
  return output && output.jobId === jobId ? output.lines : [];
}
