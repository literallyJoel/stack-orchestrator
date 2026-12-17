// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { api, type OverlayPreview as Preview } from "@/lib/api";
import { OverlayPreview } from "./OverlayPreview";

vi.mock("@/lib/api", () => ({
  api: { previewOverlay: vi.fn() },
}));

const preview: Preview = {
  repos: [{ repo: "accounts", branch: "accounts_admin_integration", worktree: "/w/accounts", exists: true, pre: ["Install"], post: [] }],
  rebuilt: ["dev-box"],
  added: [{ name: "admin-backend", mapped: false, suggested: ["accounts"] }],
  changed: ["traefik"],
  removed: ["localisations-studio"],
  warnings: ["admin-backend is only in the branch's compose file, and its code will not come from the branch; map it to accounts in the stack"],
};

describe("OverlayPreview", () => {

  it("lists what activation changes, with warnings first", async () => {
    vi.mocked(api.previewOverlay).mockResolvedValue(preview);
    render(<OverlayPreview overlayId="accounts-admin" />);

    expect(await screen.findByText("Check before activating")).toBeTruthy();
    expect(screen.getByText("not mapped, suggested accounts")).toBeTruthy();
    expect(screen.getByText("localisations-studio")).toBeTruthy();
    expect(screen.getByText("Their containers are stopped and removed.")).toBeTruthy();
    expect(screen.getByText("dev-box")).toBeTruthy();
    expect(screen.getByText("worktree ready")).toBeTruthy();
  });

  it("shows the error when the preview cannot be made", async () => {
    vi.mocked(api.previewOverlay).mockRejectedValue(new Error("choose a stack before previewing an overlay"));
    render(<OverlayPreview overlayId="accounts-admin" />);
    expect((await screen.findByRole("alert")).textContent).toContain("choose a stack");
  });
});
