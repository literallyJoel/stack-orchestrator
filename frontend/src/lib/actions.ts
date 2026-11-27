import { createContext, useContext } from "react";
import type { WatchJob } from "./jobToasts";
import type { JobInfo } from "./api";

/** Runs a request, shows its error in the app banner, and resolves to success. */
export type Perform = (request: Promise<unknown>) => Promise<boolean>;

/** Runs a request that starts a background job, then opens the Jobs tab. */
export type StartJob = (request: Promise<JobInfo>) => Promise<void>;

type Actions = {
  watchJob: WatchJob;
  perform: Perform;
  startJob: StartJob;
  /** Changes whenever a job finishes or settings change, so panels reload. */
  refreshKey: number;
  /** Reloads the settings and every panel after a change outside a job. */
  onChanged: () => void;
  openOverlay: (id: string) => void;
};

const perform: Perform = (request) => request.then(
  () => true,
  () => false,
);

export const ActionsContext = createContext<Actions>({
  watchJob: () => undefined,
  perform,
  startJob: async (request) => void (await perform(request)),
  refreshKey: 0,
  onChanged: () => undefined,
  openOverlay: () => undefined,
});

export function useActions(): Actions {
  return useContext(ActionsContext);
}
