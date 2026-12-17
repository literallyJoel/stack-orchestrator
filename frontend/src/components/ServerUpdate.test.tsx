// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { connectionApi, type ConnectionState } from "@/lib/api";
import { ServerUpdate } from "./ServerUpdate";

vi.mock("@/lib/api", () => ({ connectionApi: { updateServer: vi.fn() } }));
vi.mock("./ServerConnection", () => ({ ServerConnectionTrigger: ({ children }: { children?: React.ReactNode }) => <button type="button">{children}</button> }));

const state: ConnectionState = { target: { id: "vps", transport: "ssh", label: "VPS" }, label: "VPS", local: false, status: "connected" };

it("updates a server from another build and reports a failure", async () => {
  vi.mocked(connectionApi.updateServer).mockRejectedValue(new Error("Jobs are running on the server."));
  render(<ServerUpdate state={state} update={{ appVersion: "v1.2.0", serverVersion: "v1.1.0", automatic: true }} />);
  expect(screen.getByRole("heading", { name: "Update the server" })).toBeTruthy();
  expect(screen.getByText("VPS")).toBeTruthy();
  expect(screen.getByText("v1.1.0")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Use another server" })).toBeTruthy();
  await userEvent.click(screen.getByRole("button", { name: "Update server" }));
  expect(connectionApi.updateServer).toHaveBeenCalled();
  expect((await screen.findByRole("alert")).textContent).toContain("Jobs are running");
});

it("explains the manual steps for a development build", () => {
  render(<ServerUpdate state={state} update={{ appVersion: "dev", serverVersion: "v1.1.0", automatic: false, manual: "Build the server from the same revision." }} />);
  expect(screen.queryByRole("button", { name: "Update server" })).toBeNull();
  expect(screen.getByText("Build the server from the same revision.")).toBeTruthy();
});

it("names the checkout a development build builds the server from", () => {
  render(<ServerUpdate state={state} update={{ appVersion: "dev", serverVersion: "dev", automatic: true, source: "/home/me/stack-orchestrator" }} />);
  expect(screen.getByText("/home/me/stack-orchestrator")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Update server" })).toBeTruthy();
});
