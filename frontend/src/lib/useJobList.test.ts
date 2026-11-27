// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { api, type JobInfo } from "./api";
import { useJobList } from "./useJobList";
import { useInlineJob, useJobOutput } from "./inlineJob";
import { emit, deferred } from "@/test/events";

vi.mock("@wailsio/runtime", () => import("@/test/events"));
vi.mock("./api", () => ({ api: { jobs: vi.fn(), jobOutput: vi.fn() } }));

const job = (id: string, status: JobInfo["status"]): JobInfo => ({ id, status, title: id, startedAt: "", endedAt: "" });

it("keeps live job updates received while loading job history", async () => {
  const history = deferred<JobInfo[]>();
  vi.mocked(api.jobs).mockReturnValue(history.promise);
  const { result } = renderHook(useJobList);
  const finished = job("new", "succeeded");
  const older = job("old", "failed");
  act(() => emit("job:update", finished));
  await act(async () => history.resolve([job("new", "running"), older]));
  expect(result.current.jobs).toEqual([finished, older]);
  expect(result.current.finished).toBe(1);
});

it("streams completed output reads while newer ones are pending and ignores late older reads", async () => {
  const first = deferred<string[]>();
  const second = deferred<string[]>();
  vi.mocked(api.jobOutput).mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)
    .mockResolvedValueOnce(["start", "middle", "done"]);
  const { result } = renderHook(() => useJobOutput("build", true));
  act(() => emit("job:output", { id: "build" }));
  await act(async () => first.resolve(["start"]));
  expect(result.current).toEqual(["start"]);
  await act(async () => emit("job:output", { id: "build" }));
  await act(async () => second.resolve(["start", "middle"]));
  expect(result.current).toEqual(["start", "middle", "done"]);
});

it("tracks an inline launch immediately and ignores a reply after resetting the control", async () => {
  const launch = deferred<JobInfo>();
  const { result } = renderHook(useInlineJob);
  const duplicate = vi.fn(() => launch.promise);
  act(() => {
    void result.current.run(() => launch.promise);
    void result.current.run(duplicate);
  });
  expect(duplicate).not.toHaveBeenCalled();
  expect(result.current.running).toBe(true);
  act(() => result.current.reset());
  await act(async () => launch.resolve(job("old", "running")));
  expect(result.current.running).toBe(false);
  expect(result.current.jobId).toBeNull();
});
