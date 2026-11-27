import { toast } from "sonner";
import type { JobInfo } from "@/lib/api";

type Notification = { title: string; description: string };
export type WatchJob = (id: string, details: Notification) => void;

export function createJobNotifications() {
  const watched = new Map<string, Notification>();
  let jobs: JobInfo[] = [];

  function report(job: JobInfo) {
    const details = watched.get(job.id);
    if (!details || job.status === "running") return;
    watched.delete(job.id);
    const { title, description } = details;
    if (job.status === "succeeded") {
      toast.success(`${title} finished`, { description: `${description}. The full log is in the Jobs tab.` });
    } else if (job.status === "cancelled") {
      toast.info(`${title} cancelled`, { description });
    } else {
      toast.error(`${title} stopped`, {
        description: job.error || `${description}. The log is in the Jobs tab.`,
        duration: 12000,
      });
    }
  }

  const watchJob: WatchJob = (id, details) => {
    watched.set(id, details);
    const job = jobs.find((job) => job.id === id);
    if (job) report(job);
  };

  return {
    watchJob,
    update(current: JobInfo[]) {
      jobs = current;
      jobs.forEach(report);
    },
  };
}
