// @vitest-environment jsdom
import { render, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { api, type Stack } from "@/lib/api";
import { RunningFrom } from "./RunningFrom";
import { asAdmin } from "@/test/permissions";

asAdmin();

vi.mock("@/lib/api", () => ({ api: { stackCheckouts: vi.fn() } }));

const stack: Stack = { id: "dev", name: "Dev", projectName: "dev", composeFiles: [], profiles: [], serviceRepos: {} };
const checkout = { path: "", changed: 0, ahead: 0, behind: 0, onDefault: false, overlay: "" };

it("names the branch each repo runs from", async () => {
  vi.mocked(api.stackCheckouts).mockResolvedValue([
    { ...checkout, repo: "api", branch: "main", onDefault: true },
    { ...checkout, repo: "web", branch: "feat/billing", changed: 2 },
  ]);
  render(<RunningFrom stack={stack} />);
  expect(screen.getByText("Main checkouts")).toBeTruthy();
  const rows = await screen.findAllByRole("listitem");
  expect(within(rows[0]).getByText("main")).toBeTruthy();
  expect(within(rows[0]).getByText("default")).toBeTruthy();
  expect(within(rows[1]).getByText("feat/billing")).toBeTruthy();
  expect(within(rows[1]).getByText("2 changed")).toBeTruthy();
});

it("marks the repos an overlay supplies and offers the main checkouts", async () => {
  vi.mocked(api.stackCheckouts).mockResolvedValue([{ ...checkout, repo: "web", branch: "feat/login", overlay: "login" }]);
  render(<RunningFrom stack={stack} activeOverlayId="login" />);
  expect(screen.getByRole("button", { name: "login" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Use main checkouts" })).toBeTruthy();
  const row = await screen.findByRole("listitem");
  expect(within(row).getByText("login")).toBeTruthy();
});
