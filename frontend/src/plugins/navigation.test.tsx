// @vitest-environment jsdom
import { act, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { handleNavigation, navigate, useCanNavigate } from "./navigation";

function Probe() {
  return <p>{useCanNavigate() ? "can navigate" : "cannot navigate"}</p>;
}

it("tells a card whether navigating goes anywhere, as screens come and go", () => {
  render(<Probe />);
  expect(screen.getByText("cannot navigate")).toBeTruthy();
  // Nothing is listening, as in dashboard-only mode: navigating does nothing.
  expect(() => navigate({ page: "jobs" })).not.toThrow();

  const open = vi.fn();
  let stop = () => {};
  act(() => { stop = handleNavigation(open); });
  expect(screen.getByText("can navigate")).toBeTruthy();
  navigate({ page: "jobs", params: { job: "1" } });
  expect(open).toHaveBeenCalledWith({ page: "jobs", params: { job: "1" } });

  act(() => stop());
  expect(screen.getByText("cannot navigate")).toBeTruthy();
});
