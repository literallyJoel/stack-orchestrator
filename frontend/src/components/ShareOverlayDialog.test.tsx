// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { api, type Overlay } from "@/lib/api";
import * as host from "@/lib/host";
import { asAdmin } from "@/test/permissions";
import { ShareOverlayDialog } from "./ShareOverlayDialog";

asAdmin();

vi.mock("@/lib/api", () => ({ api: { shareOverlay: vi.fn() } }));

const overlay = {
  id: "checkout",
  repos: [{ repo: "api", branch: "feat/checkout", pre: [{ name: "Install", run: "npm ci" }] }, { repo: "notes", branch: "feat/checkout" }],
  env: { TOKEN: "x" },
} as unknown as Overlay;

describe("ShareOverlayDialog", () => {
  it("shares without steps until asked, and copies what it shows", async () => {
    const user = userEvent.setup();
    const copy = vi.spyOn(host, "copyText").mockResolvedValue();
    vi.mocked(api.shareOverlay).mockImplementation(async (_id, includeSteps) => ({
      text: includeSteps ? '{"name": "checkout", "steps": true}' : '{"name": "checkout"}',
      noOrigin: ["notes"],
    }));
    render(<ShareOverlayDialog overlay={overlay} />);

    await user.click(screen.getByRole("button", { name: "Share…" }));
    const text = screen.getByLabelText("Overlay to share") as HTMLTextAreaElement;
    await waitFor(() => expect(text.value).toBe('{"name": "checkout"}'));
    expect(api.shareOverlay).toHaveBeenLastCalledWith("checkout", false);
    expect(screen.getByText(/notes has no origin remote/)).toBeTruthy();
    expect(screen.getByText(/environment variables stay here/)).toBeTruthy();

    await user.click(screen.getByRole("switch"));
    await waitFor(() => expect(text.value).toBe('{"name": "checkout", "steps": true}'));
    expect(api.shareOverlay).toHaveBeenLastCalledWith("checkout", true);

    await user.click(screen.getByRole("button", { name: "Copy" }));
    expect(copy).toHaveBeenCalledWith('{"name": "checkout", "steps": true}');

    vi.mocked(api.shareOverlay).mockReturnValueOnce(new Promise(() => {}));
    await user.click(screen.getByRole("switch"));
    expect((screen.getByLabelText("Overlay to share") as HTMLTextAreaElement).value).toBe("");
    expect((screen.getByRole("button", { name: "Copy" }) as HTMLButtonElement).disabled).toBe(true);
  });
});
