// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test, vi } from "vitest";
import { connectionApi } from "@/lib/api";
import { ServerPathPicker } from "./ServerPathPicker";

vi.mock("@/lib/api", () => ({ connectionApi: { listFiles: vi.fn() } }));

test("cannot select the previous folder while a different path is shown", async () => {
  const listing = { parent: "/", home: "/home/agent", entries: [{ name: "old", dir: true }] };
  vi.mocked(connectionApi.listFiles)
    .mockResolvedValueOnce({ ...listing, path: "/srv" })
    .mockResolvedValueOnce({ ...listing, path: "/data", entries: [] });
  const select = vi.fn();
  const user = userEvent.setup();
  render(<ServerPathPicker folder label="Choose folder" onSelect={select} />);
  await user.click(screen.getByRole("button", { name: "Choose folder" }));
  const input = await screen.findByDisplayValue("/srv");
  await user.clear(input);
  await user.type(input, "/data");
  expect(screen.queryByRole("button", { name: "old" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Use this folder" })).toBeNull();
  await user.keyboard("{Enter}");
  await user.click(await screen.findByRole("button", { name: "Use this folder" }));
  expect(select).toHaveBeenCalledWith("/data");
});

test("selects a Compose file from the remote filesystem without submitting the stack form", async () => {
  vi.mocked(connectionApi.listFiles)
    .mockResolvedValueOnce({
      path: "/srv",
      parent: "/",
      home: "/home/agent",
      entries: [{ name: "my project", dir: true }, { name: "README.md", dir: false }],
    })
    .mockResolvedValueOnce({
      path: "/srv/my project",
      parent: "/srv",
      home: "/home/agent",
      entries: [{ name: "compose.yml", dir: false }],
    });
  const onSelect = vi.fn();
  const onSubmit = vi.fn();
  const user = userEvent.setup();
  render(<form onSubmit={onSubmit}><ServerPathPicker label="Add file" onSelect={onSelect} /></form>);

  await user.click(screen.getByRole("button", { name: "Add file" }));
  await user.click(await screen.findByRole("button", { name: "my project" }));
  await user.click(await screen.findByRole("button", { name: "compose.yml" }));

  expect(connectionApi.listFiles).toHaveBeenLastCalledWith("/srv/my project");
  expect(onSelect).toHaveBeenCalledWith("/srv/my project/compose.yml");
  expect(onSubmit).not.toHaveBeenCalled();
});
