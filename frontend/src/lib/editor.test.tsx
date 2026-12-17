// @vitest-environment jsdom
import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { api, type EditorChoice } from "@/lib/api";
import { deferred } from "@/test/events";
import { EditorButton, EditorProvider, useEditor } from "./editor";

const openInEditor = vi.hoisted(() => vi.fn<(path: string) => Promise<void>>());
vi.mock("@/lib/api", () => ({
  api: { editor: vi.fn(), setEditor: vi.fn(), openInEditor },
}));
const openURL = vi.hoisted(() => vi.fn());
vi.mock("@/lib/host", () => ({ openURL }));

const vscode = { id: "vscode", name: "VS Code", installed: false, downloadUrl: "https://code.visualstudio.com/download" };
const zed = { id: "zed", name: "Zed", installed: true, downloadUrl: "https://zed.dev/download" };
const choice = (selected: typeof vscode, available = true): EditorChoice => ({ selected, editors: [vscode, zed], available });

function OpenButton() {
  const editor = useEditor();
  return <EditorButton path="/work/api">Open in {editor.name}</EditorButton>;
}

describe("EditorProvider", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    openInEditor.mockResolvedValue(undefined);
    vi.mocked(api.setEditor).mockResolvedValue(undefined);
  });

  it("opens the folder in the chosen editor when it is installed", async () => {
    vi.mocked(api.editor).mockResolvedValue(choice(zed));
    render(<EditorProvider><OpenButton /></EditorProvider>);

    await userEvent.click(await screen.findByRole("button", { name: "Open in Zed" }));
    await waitFor(() => expect(openInEditor).toHaveBeenCalledWith("/work/api"));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("offers a download or another installed editor when the chosen one is missing", async () => {
    const user = userEvent.setup();
    vi.mocked(api.editor).mockResolvedValue(choice(vscode));
    render(<EditorProvider><OpenButton /></EditorProvider>);

    await user.click(await screen.findByRole("button", { name: "Open in VS Code" }));
    expect(await screen.findByRole("dialog", { name: "VS Code isn’t installed" })).toBeTruthy();
    expect(openInEditor).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: "Download VS Code" }));
    expect(openURL).toHaveBeenCalledWith(vscode.downloadUrl);

    vi.mocked(api.editor).mockResolvedValue(choice(zed));
    await user.click(screen.getByRole("button", { name: "Use Zed" }));
    await waitFor(() => expect(openInEditor).toHaveBeenCalledWith("/work/api"));
    expect(api.setEditor).toHaveBeenCalledWith("zed");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("only launches the fallback once and lets the user retry after a failure", async () => {
    const user = userEvent.setup();
    const start = deferred<void>();
    vi.mocked(api.editor).mockResolvedValue(choice(vscode));
    openInEditor.mockImplementationOnce(async () => {
      await start.promise;
      throw new Error("Editor failed to start");
    });
    render(<EditorProvider><OpenButton /></EditorProvider>);
    await user.click(await screen.findByRole("button", { name: "Open in VS Code" }));
    vi.mocked(api.editor).mockResolvedValue(choice(zed));
    const useZed = await screen.findByRole("button", { name: "Use Zed" });
    await user.dblClick(useZed);
    expect(openInEditor).toHaveBeenCalledTimes(1);
    start.resolve();
    expect((await screen.findByRole("alert")).textContent).toContain("Editor failed to start");
    await user.click(useZed);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(openInEditor).toHaveBeenCalledTimes(2);
  });

  it("keeps worktrees in similarly named sibling folders outside the editor's workspace", async () => {
    vi.mocked(api.editor).mockResolvedValue(choice(zed));
    render(
      <EditorProvider workspaceRoot="/work/">
        <OpenButton />
        <EditorButton path="/work-other/api">External checkout</EditorButton>
      </EditorProvider>,
    );
    const outside = screen.getByRole("button", { name: "External checkout" });
    expect(outside.getAttribute("aria-description")).toContain("outside the workspace");
    await userEvent.click(outside);
    expect(openInEditor).not.toHaveBeenCalled();
    await userEvent.click(await screen.findByRole("button", { name: "Open in Zed" }));
    await waitFor(() => expect(openInEditor).toHaveBeenCalledWith("/work/api"));
  });

  it("turns Open in editor off, saying why, when the server's connection can't open an editor", async () => {
    vi.mocked(api.editor).mockResolvedValue(choice(zed, false));
    render(<EditorProvider><EditorButton path="/work/api" title="Open in Zed">Open</EditorButton></EditorProvider>);

    await waitFor(() => expect(screen.getByRole("button", { name: "Open" })).toHaveProperty("disabled", true));
    expect(screen.getByTitle("This connection can’t open an editor")).toBeTruthy();
  });
});
