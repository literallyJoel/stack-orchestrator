// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import Explore from "../../../plugins/logs/ui/src/Explore.jsx";
import Volume from "../../../plugins/logs/ui/src/Volume.jsx";

const sdk = vi.hoisted(() => ({
  call: vi.fn(), host: { copyText: vi.fn() }, toast: vi.fn(), can: vi.fn(), navigate: vi.fn(),
  useCanNavigate: () => true,
  useStacksOverview: () => [{ id: "shop", name: "Shop", active: true }, { id: "ops", name: "Ops" }],
  useRunning: () => ({ services: [{ service: "api", repos: [] }, { service: "web", repos: [] }] }),
  useActivity: () => [
    { id: 2, stack: "ops", time: "2026-12-18T10:04:00Z", kind: "container.restarted", message: "Other stack" },
    { id: 1, stack: "shop", time: "2026-12-18T10:01:55Z", kind: "overlay.switched", message: "Review", branches: { web: "fix/tax" } },
  ],
}));
vi.mock("@stack-orchestrator/ui-sdk", async () => ({ ...sdk, ...await import("@/components/Select") }));

const end = "2026-12-18T10:15:00Z";
const start = "2026-12-18T10:00:00Z";
const buckets = [{ time: start, count: 4, errors: 2 }, { time: "2026-12-18T10:10:00Z", count: 1, errors: 0 }];
const marker = { time: "2026-12-18T10:02:00Z", marker: "Release", source: "updates", message: "Published", fields: { "commit.api": "c3f23" } };
const result = {
  start, end, buckets, step: 600,
  entries: [
    marker,
    { time: "2026-12-18T10:05:00Z", service: "api", source: "audit", message: "Lease expired", fields: { region: "eu" } },
    { time: "2026-12-18T10:07:00Z", service: "api", message: "Connection failed" },
  ],
};
const searches = () => sdk.call.mock.calls.filter(([name]) => name === "logs.Search").map(([, q]) => q);
const button = (name: string) => screen.getByRole("button", { name });

describe("Logs", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    // jsdom has no layout. Report a fixed plot width for marker clustering.
    vi.stubGlobal("ResizeObserver", class {
      private notify: ResizeObserverCallback;
      constructor(notify: ResizeObserverCallback) { this.notify = notify; }
      observe(target: Element) {
        this.notify([{ target, contentRect: { width: 640, height: 350 } } as ResizeObserverEntry], this as ResizeObserver);
      }
      unobserve() {}
      disconnect() {}
    });
    vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(350);
    localStorage.clear();
    sdk.can.mockReturnValue(true);
    sdk.call.mockImplementation(async (method) => {
      if (method === "logs.Recent") return [marker];
      if (method === "logs.Volume") return buckets;
      return result;
    });
  });
  afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

  it("opens a service, preserves typed text across filters and searches multiple services", async () => {
    const user = userEvent.setup();
    render(<Explore params={{ stack: "shop", service: "api" }} />);
    await screen.findByText("Connection failed");
    expect(searches()[0]).toMatchObject({ stack: "shop", services: ["api"] });
    await user.type(screen.getByLabelText("Search messages"), "gateway");
    await user.selectOptions(screen.getByLabelText("Service"), "web");
    await user.selectOptions(screen.getByLabelText("Severity"), "error");
    expect(searches().pop()).toMatchObject({ text: "gateway", services: ["api", "web"], level: "error" });
    await user.click(button("Reset"));
    expect(searches().pop()).toMatchObject({ text: "", services: [], level: "" });
  });

  it("shows preceding revisions, hides only markers and lets a plugin line drive a field filter", async () => {
    const user = userEvent.setup();
    render(<Explore />);
    await user.click(await screen.findByText("Lease expired"));
    const detail = within(screen.getByLabelText("Entry details"));
    expect(detail.getByText(/fix\/tax/)).toBeTruthy();
    expect(detail.getByText(/c3f23/)).toBeTruthy();
    expect(screen.queryByText(/Other stack/)).toBeNull();
    await user.click(screen.getByLabelText("Show context"));
    const lines = within(screen.getByLabelText("Log entries"));
    expect(lines.queryByText("Published")).toBeNull();
    expect(lines.queryByText("Review")).toBeNull();
    expect(lines.getByText("Lease expired")).toBeTruthy();
    await user.click(button("Filter"));
    expect(searches().pop()).toMatchObject({ field: "region", value: "eu" });
  });

  it("jumps to a marker and supports keyboard selection of a partial time bucket", async () => {
    const user = userEvent.setup();
    render(<Explore />);
    await screen.findByText("Connection failed");
    await user.selectOptions(screen.getByLabelText("Jump to event"), "0");
    expect(searches().pop()).toMatchObject({ end: "2026-12-18T10:03:00.000Z", seconds: 300 });
    const bars = within(await screen.findByLabelText("Log volume")).getAllByRole("button");
    bars[0].focus();
    await user.keyboard("{ArrowRight}{Enter}");
    expect(searches().pop()).toMatchObject({ end: "2026-12-18T10:15:00.000Z", seconds: 300 });
  });

  it("groups nearby markers by source, selects an individual event and highlights the matching lines", async () => {
    const user = userEvent.setup();
    const published = { ...marker, time: "2026-12-18T10:02:05Z", message: "Promoted" };
    const outside = { time: "2026-12-18T10:10:00Z", service: "api", message: "Next interval" };
    sdk.call.mockResolvedValueOnce({ ...result, entries: [marker, published, ...result.entries.slice(1), outside] });
    render(<Explore />);
    const pin = await screen.findByRole("button", { name: /^Release .*Published[\s\S]*Promoted/ });
    expect(pin.textContent).toMatch(/^2/);
    // Two ten-minute bars occupy 640px, even though only half of the last bar is in range.
    expect(parseFloat(pin.style.left)).toBeCloseTo(64);
    expect(screen.getByRole("button", { name: /^Overlay switch .*Review/ })).toBeTruthy();
    await user.click(pin);
    const details = within(screen.getByLabelText("Selected event"));
    expect(details.getByText(/4 container lines · 2 errors/)).toBeTruthy();
    await user.click(details.getByText(/Release · Promoted/));
    expect(parseFloat(pin.style.left)).toBeCloseTo(66.67);
    const lines = within(screen.getByLabelText("Log entries"));
    expect(lines.getByText("Promoted").closest("button")?.getAttribute("aria-current")).toBe("true");
    expect(lines.getByText("Lease expired").closest("button")?.hasAttribute("data-overlap")).toBe(true);
    expect(lines.getByText("Next interval").closest("button")?.hasAttribute("data-overlap")).toBe(false);
    await user.click(button("Zoom to interval"));
    expect(searches().pop()).toMatchObject({ seconds: 600, end: "2026-12-18T10:10:00.000Z" });
  });

  it("remembers hidden event types by stack without hiding ordinary plugin records or requerying", async () => {
    const user = userEvent.setup();
    const view = render(<Explore />);
    await user.click(await screen.findByRole("button", { name: "Events · 2/2" }));
    await user.click(screen.getByRole("checkbox", { name: /Release updates/ }));
    expect(screen.queryByText("Published")).toBeNull();
    expect(screen.getByText("Review")).toBeTruthy();
    expect(screen.getByLabelText("Jump to event").textContent).not.toContain("Published");
    expect(searches()).toHaveLength(1);
    view.unmount();
    render(<Explore />);
    await user.click(await screen.findByRole("button", { name: "Events · 1/2" }));
    await user.click(button("Hide all"));
    expect(screen.queryByLabelText("Jump to event")).toBeNull();
    expect(screen.queryByText("Review")).toBeNull();
    expect(screen.getByText("Lease expired")).toBeTruthy();
    await user.selectOptions(screen.getByLabelText("Stack"), "ops");
    await screen.findByText("Published");
    await user.selectOptions(screen.getByLabelText("Stack"), "shop");
    await user.click(await screen.findByRole("button", { name: "Events · 0/2" }));
    await user.click(button("Show all"));
    expect(screen.getByText("Published")).toBeTruthy();
  });

  it("keeps the compact view across stacks and lets overlapping events share a guide", async () => {
    const user = userEvent.setup();
    render(<Explore />);
    await user.click(await screen.findByRole("button", { name: "Events · 2/2" }));
    await user.click(screen.getByLabelText("Compact"));
    const pin = screen.getByRole("button", { name: /^Overlay switch [\s\S]*Release / });
    await user.click(pin);
    const details = within(screen.getByLabelText("Selected event"));
    await user.click(details.getByText(/Release · Published/));
    expect(details.getByText("Release")).toBeTruthy();
    await user.selectOptions(screen.getByLabelText("Stack"), "ops");
    await user.click(await screen.findByRole("button", { name: "Events · 2/2" }));
    expect((screen.getByLabelText("Compact") as HTMLInputElement).checked).toBe(true);
  });

  it("keeps saved searches relative and shares a fixed interval without importing a different stack", async () => {
    const user = userEvent.setup();
    render(<Explore params={{ stack: "shop", service: "api" }} />);
    await screen.findByText("Connection failed");
    await user.click(button("Views"));
    await user.type(screen.getByLabelText("View name"), "My search");
    await user.click(button("Save"));
    await user.click(button("Copy view"));
    const view = sdk.host.copyText.mock.calls[0][0];
    expect(view).not.toContain("shop");
    await user.click(button("Reset"));
    await user.click(button("My search"));
    expect(searches().pop().services).toEqual(["api"]);
    expect(searches().pop().end).toBeUndefined();
    await user.selectOptions(screen.getByLabelText("Stack"), "ops");
    await user.click(button("Views"));
    expect(screen.queryByText("My search")).toBeNull();
    await user.click(screen.getByLabelText("Shared view"));
    await user.paste(view + "&stack=shop&project=private");
    await user.click(button("Open"));
    expect(searches().pop()).toMatchObject({ stack: "ops", services: ["api"], end: "2026-12-18T10:15:00.000Z" });
    expect(searches().pop()).not.toHaveProperty("project");
  });

  it("follows new lines, freezes during an in-flight refresh and catches up on resume", async () => {
    const user = userEvent.setup();
    render(<Explore />);
    await screen.findByText("Connection failed");
    const next = { ...result, entries: [{ time: end, service: "api", message: "Recovered" }], truncated: true };
    sdk.call.mockResolvedValueOnce(next);
    await user.click(button("Go live"));
    await screen.findByText("Recovered");
    expect(screen.getByText(/skip lines/)).toBeTruthy();

    let complete!: (value: typeof result) => void;
    sdk.call.mockReturnValueOnce(new Promise((resolve) => { complete = resolve; }));
    await act(async () => { document.dispatchEvent(new Event("visibilitychange")); });
    await user.click(button("Pause live"));
    await act(async () => { complete(result); });
    expect(screen.getByText("Recovered")).toBeTruthy();
    await user.click(button("Resume live"));
    await screen.findByText("Connection failed");
  });

  it("recovers from a disconnected backend on retry", async () => {
    const user = userEvent.setup();
    sdk.call.mockRejectedValueOnce(new Error("Storage unavailable"));
    render(<Explore />);
    expect((await screen.findByRole("alert")).textContent).toContain("Storage unavailable");
    await user.click(button("Retry"));
    await screen.findByText("Connection failed");
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  });

  it("only requests aggregates on a dashboard without access to entries", async () => {
    sdk.can.mockReturnValue(false);
    render(<Volume stack={{ id: "shop" }} />);
    await screen.findByText("2 errors · 40.0%");
    expect(screen.queryByText("Explore logs")).toBeNull();
    expect(sdk.call.mock.calls).toEqual([["logs.Volume", "shop"]]);
  });
});
