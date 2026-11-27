import { useEffect, useState } from "react";
import { Events } from "@wailsio/runtime";
import { api, type JobInfo } from "./api";
import { createJobNotifications } from "./jobToasts";

export function useJobList() {
  const [jobs, setJobs] = useState<JobInfo[]>([]);
  const [finished, setFinished] = useState(0);
  const [notifications] = useState(createJobNotifications);
  useEffect(() => notifications.update(jobs), [jobs, notifications]);

  useEffect(() => {
    let active = true;
    const off = Events.On("job:update", (ev) => {
      const job = ev.data as JobInfo;
      setJobs((prev) => [job, ...prev.filter((j) => j.id !== job.id)]);
      if (job.status !== "running") setFinished((n) => n + 1);
    });
    api.jobs().then((snapshot) => {
      if (!active) return;
      setJobs((updates) => {
        const updated = new Set(updates.map((job) => job.id));
        return [...updates, ...snapshot.filter((job) => !updated.has(job.id))];
      });
    }, console.error);
    return () => {
      active = false;
      off();
    };
  }, []);

  return { jobs, finished, watchJob: notifications.watchJob };
}
