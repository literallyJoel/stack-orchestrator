// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Approval } from "@/lib/api";
import { ApprovalRequests } from "./ApprovalRequests";
import { deferred, emit } from "@/test/events";

const approvalApi = vi.hoisted(() => ({
  pending: vi.fn<() => Promise<Approval[]>>(),
  decide: vi.fn<(id: string, approve: boolean) => Promise<void>>(),
}));
vi.mock("@/lib/api", () => ({ approvalApi }));
vi.mock("@/lib/host", () => import("@/test/events"));

const req: Approval = { id: "req-1", tool: "overlay_activate", client: "claude-code", badge: "interrupting", summary: "id: overlay-a", asked: "2026-12-17T11:00:00Z" };
const next = { ...req, id: "req-2", client: "reviewer", asked: "2026-12-17T11:01:00Z" };
const button = (name: string) => screen.findByRole("button", { name });

beforeEach(() => {
  vi.resetAllMocks();
  approvalApi.pending.mockResolvedValue([]);
  approvalApi.decide.mockImplementation(async (id) => emit("approval.closed", { id }));
});

it("merges events with outstanding requests without reviving answered ones", async () => {
  const pending = deferred<Approval[]>();
  approvalApi.pending.mockReturnValueOnce(pending.promise);
  render(<ApprovalRequests />);
  act(() => {
    emit("approval.requested", req);
    emit("approval.closed", { id: next.id });
  });
  await act(async () => pending.resolve([req, next]));
  await userEvent.click(await button("Review 1 request"));
  expect(await screen.findByText("id: overlay-a")).toBeTruthy();
  await userEvent.click(await button("Approve"));
  expect(approvalApi.decide).toHaveBeenCalledWith(req.id, true);
  await waitFor(() => expect(screen.queryByRole("button", { name: "Review 1 request" })).toBeNull());
});

it("keeps the selected request stable as others arrive, close or move in the queue", async () => {
  const user = userEvent.setup();
  approvalApi.pending.mockResolvedValueOnce([next, req]);
  render(<ApprovalRequests />);
  await user.click(await button("Review 2 requests"));
  expect(await screen.findByText(/claude-code/)).toBeTruthy();
  await user.click(await button("Next request"));
  expect(await screen.findByText(/reviewer/)).toBeTruthy();
  act(() => {
    emit("approval.requested", { ...req, id: "new" });
    emit("approval.closed", { id: req.id });
  });
  expect(screen.getByText(/reviewer/)).toBeTruthy();
  act(() => emit("approval.closed", { id: next.id }));
  expect(screen.queryByRole("dialog")).toBeNull();
  await user.click(await button("Review 1 request"));
  await user.keyboard("{Escape}");
  expect(approvalApi.decide).not.toHaveBeenCalled();
  expect(await button("Review 1 request")).toBeTruthy();
});

it("keeps failed decisions available to retry and prevents double submission", async () => {
  const user = userEvent.setup();
  const saving = deferred<void>();
  approvalApi.pending.mockResolvedValue([req]);
  approvalApi.decide.mockRejectedValueOnce(new Error("Lost connection")).mockReturnValueOnce(saving.promise);
  render(<ApprovalRequests />);
  await user.click(await button("Review 1 request"));
  await user.click(await button("Approve"));
  expect((await screen.findByRole("alert")).textContent).toContain("Lost connection");
  await user.dblClick(await button("Deny"));
  expect(approvalApi.decide).toHaveBeenCalledTimes(2);
  expect(approvalApi.decide).toHaveBeenLastCalledWith(req.id, false);
  await act(async () => saving.resolve());
});

it("lets the user recover a missed request when the initial read failed", async () => {
  approvalApi.pending.mockRejectedValueOnce(new Error("Unavailable")).mockResolvedValueOnce([req]);
  render(<ApprovalRequests />);
  await userEvent.click(await button("Retry loading requests"));
  expect(await button("Review 1 request")).toBeTruthy();
});
