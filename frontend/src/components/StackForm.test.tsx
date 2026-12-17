// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { api, type FileService } from "@/lib/api";
import { StackForm } from "./StackForm";
import { StackDialog } from "./StackDialog";
import { deferred } from "@/test/events";

vi.mock("@/lib/api", () => ({
  api: {
    pickComposeFiles: vi.fn(),
    describeFiles: vi.fn(),
    repoNames: vi.fn(),
    saveStack: vi.fn(),
  },
}));

function filesDefine(services: Partial<FileService>[], profiles: string[] = [], skipped: string[] = []) {
  vi.mocked(api.describeFiles).mockResolvedValue({
    profiles,
    skipped,
    services: services.map((s) => ({ name: "", built: false, suggested: [], ...s })),
  });
}

describe("StackForm", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    filesDefine([]);
    vi.mocked(api.repoNames).mockResolvedValue([]);
  });

  it("starts each service from the suggested repos and saves them", async () => {
    const user = userEvent.setup();
    vi.mocked(api.pickComposeFiles).mockResolvedValue(["/work/app/compose.yml"]);
    filesDefine([{ name: "dev-box", built: true, suggested: ["docker-development-environment"] }, { name: "redis" }]);
    vi.mocked(api.repoNames).mockResolvedValue(["docker-development-environment", "accounts"]);
    vi.mocked(api.saveStack).mockResolvedValue(undefined);
    render(<StackForm onSaved={vi.fn()} />);

    await user.type(screen.getByLabelText("Name"), "Main");
    await user.click(screen.getByRole("button", { name: "Choose files" }));
    expect(await screen.findByText("docker-development-environment")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Save stack" }));

    await waitFor(() =>
      expect(api.saveStack).toHaveBeenCalledWith(
        expect.objectContaining({ serviceRepos: { "dev-box": ["docker-development-environment"] } }),
      ),
    );
  });

  it("enables Save only once a name and a compose file are provided", async () => {
    const user = userEvent.setup();
    vi.mocked(api.pickComposeFiles).mockResolvedValue(["/work/app/compose.yml"]);
    render(<StackForm onSaved={vi.fn()} />);

    const save = screen.getByRole("button", { name: "Save stack" });
    expect((save as HTMLButtonElement).disabled).toBe(true);

    await user.type(screen.getByLabelText("Name"), "Main");
    expect((save as HTMLButtonElement).disabled).toBe(true);

    await user.click(screen.getByRole("button", { name: "Choose files" }));
    await waitFor(() => expect((save as HTMLButtonElement).disabled).toBe(false));
  });

  it("suggests existing tags and saves several tags per service", async () => {
    const user = userEvent.setup();
    vi.mocked(api.saveStack).mockResolvedValue(undefined);
    filesDefine([{ name: "redis" }]);
    render(<StackForm
      initial={{
        id: "main", name: "Main", composeFiles: ["/w/compose.yml"], projectName: "w", profiles: [], serviceRepos: {},
        serviceTags: { redis: ["Remove me"], "other-service": ["Keep me"] },
      }}
      onSaved={vi.fn()}
    />);

    const input = await screen.findByRole("combobox", { name: "Tag for redis" });
    await user.click(screen.getByRole("button", { name: "Remove tag Remove me from redis" }));
    await user.type(input, "Keep");
    await user.click(await screen.findByRole("option", { name: "Keep me" }));
    await user.type(input, "Platform / Cache{Enter}");
    await user.type(input, "Local");
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("button", { name: "Save stack" }));

    expect(api.saveStack).toHaveBeenCalledOnce();
    expect(api.saveStack).toHaveBeenCalledWith(expect.objectContaining({
      serviceTags: { redis: ["Keep me", "Platform/Cache", "Local"], "other-service": ["Keep me"] },
    }));
  });

  it("shows the compose error next to the form and does not finish", async () => {
    const user = userEvent.setup();
    const onSaved = vi.fn();
    vi.mocked(api.pickComposeFiles).mockResolvedValue(["/work/app/compose.yml"]);
    vi.mocked(api.saveStack).mockRejectedValue(new Error("services must be a mapping"));
    render(<StackForm onSaved={onSaved} />);

    await user.type(screen.getByLabelText("Name"), "Main");
    await user.click(screen.getByRole("button", { name: "Choose files" }));
    await user.click(screen.getByRole("button", { name: "Save stack" }));

    expect((await screen.findByRole("alert")).textContent).toContain("services must be a mapping");
    expect(onSaved).not.toHaveBeenCalled();
    await user.type(screen.getByLabelText("Name"), " edited");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("offers the profiles the chosen files define and saves the ticked ones", async () => {
    const user = userEvent.setup();
    const onSaved = vi.fn();
    vi.mocked(api.pickComposeFiles).mockResolvedValue(["/work/app/compose.yml"]);
    filesDefine([], ["openapi-studio", "payment-functions"]);
    vi.mocked(api.saveStack).mockResolvedValue(undefined);
    render(<StackForm onSaved={onSaved} />);

    await user.type(screen.getByLabelText("Name"), "Main");
    await user.click(screen.getByRole("button", { name: "Choose files" }));
    await user.click(await screen.findByRole("checkbox", { name: "openapi-studio" }));
    await user.click(screen.getByRole("button", { name: "Save stack" }));

    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(vi.mocked(api.saveStack).mock.calls[0][0].profiles).toEqual(["openapi-studio"]);
  });

  it("keeps a saved profile that the files no longer define, marked as missing", async () => {
    render(
      <StackForm
        initial={{ id: "main", name: "Main", composeFiles: ["/w/compose.yml"], projectName: "w", profiles: ["gone"], serviceRepos: {} }}
        onSaved={vi.fn()}
      />,
    );
    expect(await screen.findByText("not in these files")).toBeTruthy();
    expect(screen.getByRole("checkbox", { name: "gone" }).getAttribute("aria-checked")).toBe("true");
  });

  it("lists services only an overlay defines, mapped to the repo they probably run from", async () => {
    const user = userEvent.setup();
    vi.mocked(api.pickComposeFiles).mockResolvedValue(["/work/dde/docker-compose.yml"]);
    filesDefine(
      [{ name: "dev-box" }, { name: "admin-backend", overlay: "accounts-admin", built: true, suggested: ["accounts"] }],
      [],
      ["old-overlay: worktree missing"],
    );
    vi.mocked(api.repoNames).mockResolvedValue(["docker-development-environment", "accounts"]);
    vi.mocked(api.saveStack).mockResolvedValue(undefined);
    render(<StackForm onSaved={vi.fn()} />);

    await user.type(screen.getByLabelText("Name"), "Main");
    await user.click(screen.getByRole("button", { name: "Choose files" }));
    expect(await screen.findByText("Only in overlay accounts-admin")).toBeTruthy();
    expect(screen.getByText(/Services from overlay old-overlay/)).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Save stack" }));

    await waitFor(() => expect(api.saveStack).toHaveBeenCalled());
    const saved = vi.mocked(api.saveStack).mock.calls[0][0];
    expect(saved.serviceRepos).toEqual({ "admin-backend": ["accounts"] });
  });

  it("flags a service mapped to a repo the workspace does not have", async () => {
    vi.mocked(api.pickComposeFiles).mockResolvedValue(["/work/dde/docker-compose.yml"]);
    filesDefine([{ name: "dev-box" }]);
    vi.mocked(api.repoNames).mockResolvedValue(["docker-development-environment"]);
    render(
      <StackForm
        initial={{
          id: "main",
          name: "Main",
          projectName: "dde",
          composeFiles: ["/work/dde/docker-compose.yml"],
          profiles: [],
          serviceRepos: { "dev-box": ["accounts"] },
        }}
        onSaved={vi.fn()}
      />,
    );
    expect(await screen.findByText(/dev-box runs from accounts, which is not in the workspace/)).toBeTruthy();
  });

  it("waits for discovery of the edited hook and preserves mappings for unreadable overlays", async () => {
    const user = userEvent.setup();
    const inspection = deferred<Awaited<ReturnType<typeof api.describeFiles>>>();
    vi.mocked(api.describeFiles).mockImplementation((stack) => stack.composeHook === "new-hook" ? inspection.promise :
      Promise.resolve({ profiles: [], skipped: [], services: [{ name: "old", built: true, suggested: ["previous"] }] }));
    render(<StackForm
      initial={{ id: "main", name: "Main", composeFiles: ["/w/compose.yml"], projectName: "w", profiles: [],
        serviceRepos: { hidden: ["custom"] } }}
      onSaved={vi.fn()}
    />);
    await screen.findByText("previous");
    await user.type(screen.getByLabelText("Compose hook"), "new-hook");
    await user.click(screen.getByRole("button", { name: "Save stack" }));
    expect(api.saveStack).not.toHaveBeenCalled();
    await act(async () => inspection.resolve({
      profiles: [], skipped: ["offline-overlay"], services: [{ name: "constructor", built: true, suggested: ["current"] }],
    }));
    expect(api.saveStack).toHaveBeenCalledWith(expect.objectContaining({
      composeHook: "new-hook", serviceRepos: { constructor: ["current"], hidden: ["custom"] },
    }));
  });

  it("abandons a pending save when the workspace editor closes during discovery", async () => {
    const inspection = deferred<Awaited<ReturnType<typeof api.describeFiles>>>();
    vi.mocked(api.describeFiles).mockReturnValue(inspection.promise);
    render(<StackDialog
      trigger="Edit" initial={{ id: "dev", name: "Dev", composeFiles: ["/w/compose.yml"], projectName: "w", profiles: [], serviceRepos: {} }}
      onSaved={vi.fn()}
    />);
    await userEvent.click(screen.getByRole("button", { name: "Edit" }));
    await userEvent.click(await screen.findByRole("button", { name: "Save stack" }));
    await userEvent.keyboard("{Escape}");
    await act(async () => inspection.resolve({ profiles: [], skipped: [], services: [] }));
    expect(api.saveStack).not.toHaveBeenCalled();
  });

  it("refreshes after a committed save without closing a newer draft", async () => {
    const saving = deferred<void>();
    const onSaved = vi.fn();
    vi.mocked(api.saveStack).mockReturnValueOnce(saving.promise as ReturnType<typeof api.saveStack>);
    render(<StackDialog trigger="Edit" initial={{
      id: "dev", name: "Dev", composeFiles: ["/w/compose.yml"], projectName: "w", profiles: [], serviceRepos: {},
    }} onSaved={onSaved} />);
    await userEvent.click(screen.getByRole("button", { name: "Edit" }));
    await userEvent.click(await screen.findByRole("button", { name: "Save stack" }));
    await waitFor(() => expect(api.saveStack).toHaveBeenCalled());
    await userEvent.keyboard("{Escape}");
    await userEvent.click(await screen.findByRole("button", { name: "Edit" }));
    await userEvent.type(await screen.findByLabelText("Name"), " revised");
    await act(async () => saving.resolve());
    expect(onSaved).toHaveBeenCalledOnce();
    expect(screen.getByDisplayValue("Dev revised")).toBeTruthy();
  });

  describe("endpoints", () => {
    const stack = {
      id: "dev", name: "Dev", composeFiles: ["/w/compose.yml"], projectName: "w", profiles: [], serviceRepos: {},
      endpoints: [{ url: "https://dev.example.com/health", name: "Health", expectedStatus: 204 }],
    };

    it("shows the stack's endpoints and sends none when they are not edited, so the server keeps them", async () => {
      vi.mocked(api.saveStack).mockResolvedValue(undefined);
      render(<StackForm initial={stack} onSaved={vi.fn()} />);
      expect((screen.getByLabelText("URL of endpoint 1") as HTMLInputElement).value).toBe("https://dev.example.com/health");
      expect((screen.getByLabelText("Name of endpoint 1") as HTMLInputElement).value).toBe("Health");
      expect((screen.getByLabelText("Expected status of endpoint 1") as HTMLInputElement).value).toBe("204");
      await userEvent.click(screen.getByRole("button", { name: "Save stack" }));
      await waitFor(() => expect(api.saveStack).toHaveBeenCalled());
      expect(vi.mocked(api.saveStack).mock.calls[0][0]).not.toHaveProperty("endpoints");
      expect(vi.mocked(api.saveStack).mock.calls[0][0]).not.toHaveProperty("endpointsOnly");
    });

    it("adds, edits and saves endpoints, leaving out blank rows", async () => {
      const user = userEvent.setup();
      vi.mocked(api.saveStack).mockResolvedValue(undefined);
      render(<StackForm initial={{ ...stack, endpoints: undefined }} onSaved={vi.fn()} />);
      await user.click(screen.getByRole("button", { name: "Add endpoint" }));
      await user.type(screen.getByLabelText("URL of endpoint 1"), " http://localhost:3000/ ");
      await user.type(screen.getByLabelText("Name of endpoint 1"), "App");
      await user.type(screen.getByLabelText("Expected status of endpoint 1"), "200");
      await user.click(screen.getByRole("button", { name: "Add endpoint" }));
      await user.click(screen.getByRole("checkbox", { name: "Check only these endpoints" }));
      await user.click(screen.getByRole("button", { name: "Save stack" }));
      await waitFor(() =>
        expect(api.saveStack).toHaveBeenCalledWith(expect.objectContaining({
          endpoints: [{ url: "http://localhost:3000/", name: "App", expectedStatus: 200 }],
          endpointsOnly: true,
        })),
      );
    });

    it("sends an empty list when the last endpoint is removed, which clears them", async () => {
      const user = userEvent.setup();
      vi.mocked(api.saveStack).mockResolvedValue(undefined);
      render(<StackForm initial={stack} onSaved={vi.fn()} />);
      await user.click(screen.getByRole("button", { name: "Remove endpoint 1" }));
      await user.click(screen.getByRole("button", { name: "Save stack" }));
      await waitFor(() => expect(api.saveStack).toHaveBeenCalledWith(expect.objectContaining({ endpoints: [], endpointsOnly: false })));
    });

    it("explains a URL or status the server would refuse and keeps Save off until it is fixed", async () => {
      const user = userEvent.setup();
      render(<StackForm initial={stack} onSaved={vi.fn()} />);
      const save = screen.getByRole("button", { name: "Save stack" }) as HTMLButtonElement;
      const url = screen.getByLabelText("URL of endpoint 1");
      const status = screen.getByLabelText("Expected status of endpoint 1");
      for (const address of ["ftp://example.com", "http:example.com", "https:///example.com"]) {
        await user.clear(url);
        await user.type(url, address);
        const alert = screen.getByRole("alert");
        expect(alert.textContent).toContain("starts with http:// or https://");
        expect(url.getAttribute("aria-invalid")).toBe("true");
        expect(url.getAttribute("aria-describedby")).toBe(alert.id);
        expect(status.hasAttribute("aria-invalid")).toBe(false);
        expect(save.disabled).toBe(true);
      }
      await user.clear(url);
      await user.type(url, "https://user:pass@example.com");
      expect(screen.getByRole("alert").textContent).toContain("user name or password");
      await user.clear(url);
      await user.type(url, "https://example.com/");
      expect(screen.queryByRole("alert")).toBeNull();
      await user.clear(status);
      await user.type(status, "99");
      expect(screen.getByRole("alert").textContent).toContain("100 to 599");
      expect(url.hasAttribute("aria-invalid")).toBe(false);
      expect(status.getAttribute("aria-invalid")).toBe("true");
      expect(status.getAttribute("aria-describedby")).toBe(screen.getByRole("alert").id);
      expect(save.disabled).toBe(true);
      await user.clear(status);
      expect(status.hasAttribute("aria-describedby")).toBe(false);
      expect(save.disabled).toBe(false);
    });
  });
});
