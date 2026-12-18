// @vitest-environment jsdom
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { expect, test, vi } from "vitest";
import { deferred } from "@/test/events";
import TargetForm from "../../../plugins/tailscale/ui/src/TargetForm.jsx";

const call = vi.hoisted(() => vi.fn());
vi.mock("@stack-orchestrator/ui-sdk", () => ({ call }));

const peer = { id: "stable-id", name: "staging.example.ts.net", address: "100.70.1.1", online: true };

test("stores the selected node identity and remote login independently of its name and IP", async () => {
  const user = userEvent.setup();
  const onChange = vi.fn();
  call.mockResolvedValueOnce([peer]);
  render(<form><TargetForm server={{ transport: "tailscale" }} onChange={onChange} /></form>);
  await user.type(screen.getByLabelText("Remote user"), "ubuntu");
  const picker = screen.getByRole<HTMLInputElement>("combobox", { name: "Tailscale device" });
  expect(picker.form?.checkValidity()).toBe(false);
  await user.click(picker);
  await user.click(await screen.findByRole("option", { name: /staging.*Online/ }));
  expect(picker.form?.checkValidity()).toBe(true);
  expect(call).toHaveBeenCalledWith("tailscale.Devices");
  expect(screen.getByText(peer.address)).toBeTruthy();
  expect(onChange).toHaveBeenLastCalledWith({
    transport: "tailscale", label: peer.name, settings: { device: peer.id, user: "ubuntu", path: "" },
  });
});

test("searching and choosing a device with the keyboard commits only the selected ID", async () => {
  const user = userEvent.setup();
  const onChange = vi.fn();
  call.mockResolvedValueOnce([{ ...peer, id: "other", name: "development" }, peer]);
  render(<TargetForm server={{ transport: "tailscale" }} onChange={onChange} />);
  const picker = screen.getByRole<HTMLInputElement>("combobox", { name: "Tailscale device" });
  await user.type(picker, "unknown");
  expect(await screen.findByText("No matching devices.")).toBeTruthy();
  expect(onChange).not.toHaveBeenCalled();
  await user.clear(picker);
  await user.type(picker, "staging");
  await screen.findByRole("option", { name: /staging.*Online/ });
  expect(screen.queryByRole("option", { name: /development/ })).toBeNull();
  await user.keyboard("{ArrowDown}{Enter}");
  expect(picker.value).toBe(peer.name);
  expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ settings: expect.objectContaining({ device: peer.id }) }));
});

test("a refresh updates an automatic name, and Enter on an unmatched search cannot submit the previous device", async () => {
  const user = userEvent.setup();
  const submit = vi.fn();
  const renamed = { ...peer, name: "renamed.example.ts.net" };
  call.mockResolvedValueOnce([peer]).mockResolvedValueOnce([renamed]);
  function Form() {
    const [server, setServer] = useState({ transport: "tailscale" });
    return (
      <form onSubmit={(event) => { event.preventDefault(); submit(server); }}>
        <TargetForm server={server} onChange={setServer} />
        <button>Save</button>
      </form>
    );
  }
  render(<Form />);
  await user.type(screen.getByLabelText("Remote user"), "ubuntu");
  const picker = screen.getByRole("combobox", { name: "Tailscale device" });
  await user.click(picker);
  await user.click(await screen.findByRole("option", { name: /staging.*Online/ }));
  await user.type(picker, "unknown{Enter}");
  expect(submit).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Refresh" }));
  await screen.findByDisplayValue(renamed.name);
  await user.click(screen.getByRole("button", { name: "Save" }));
  expect(submit).toHaveBeenCalledWith({ transport: "tailscale", label: renamed.name, settings: { device: peer.id, user: "ubuntu", path: "" } });
});

test("a failed refresh hides stale choices and retry resolves the saved ID again", async () => {
  const user = userEvent.setup();
  const onChange = vi.fn();
  const retry = deferred<typeof peer[]>();
  call.mockResolvedValueOnce([peer]).mockRejectedValueOnce(new Error("Connect to Tailscale")).mockReturnValueOnce(retry.promise);
  render(<TargetForm server={{ label: "Shop", settings: { device: peer.id } }} onChange={onChange} />);
  expect(await screen.findByText(peer.address)).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Refresh" }));
  expect((await screen.findByRole("alert")).textContent).toBe("Connect to Tailscale");
  const picker = screen.getByRole<HTMLInputElement>("combobox", { name: "Tailscale device" });
  expect(picker.value).toBe("");
  await user.click(picker);
  expect(screen.queryByRole("option", { name: /Online/ })).toBeNull();
  await user.keyboard("{Escape}");
  expect(screen.queryByText(peer.address)).toBeNull();
  await user.click(screen.getByRole("button", { name: "Refresh" }));
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.getByRole("status").textContent).toContain("Looking for devices");
  const renamed = { ...peer, name: "renamed", address: "100.70.1.2" };
  await act(async () => retry.resolve([renamed]));
  expect(picker.value).toBe(renamed.name);
  expect(screen.getByText(renamed.address)).toBeTruthy();
  expect(onChange).not.toHaveBeenCalled();
});

test("clearing a saved path keeps Advanced open while the user types its replacement", async () => {
  const user = userEvent.setup();
  const onChange = vi.fn();
  call.mockResolvedValueOnce([peer]);
  render(<TargetForm server={{ label: "Shop", settings: { device: peer.id, user: "remote", path: "/usr/bin/server" } }} onChange={onChange} />);
  const path = screen.getByLabelText("Server executable path");
  await user.clear(path);
  expect(path.closest("details")?.open).toBe(true);
  await user.keyboard(" /opt/server ");
  expect(onChange).toHaveBeenLastCalledWith({ label: "Shop", settings: { device: peer.id, user: "remote", path: "/opt/server" } });
});

test("refreshing after a client failure never silently replaces a removed device", async () => {
  const user = userEvent.setup();
  const onChange = vi.fn();
  call.mockRejectedValueOnce(new Error("Connect to Tailscale")).mockResolvedValueOnce([{ ...peer, online: false }]);
  render(<TargetForm server={{ label: "Shop", settings: { device: "old", user: "shop" } }} onChange={onChange} />);
  expect((await screen.findByRole("alert")).textContent).toBe("Connect to Tailscale");
  await user.click(screen.getByRole("button", { name: "Refresh" }));
  expect(await screen.findByText(/missing from your tailnet/)).toBeTruthy();
  expect(onChange).not.toHaveBeenCalled();
  await user.click(screen.getByRole("combobox", { name: "Tailscale device" }));
  await user.click(await screen.findByRole("option", { name: /staging.*Offline/ }));
  expect(onChange).toHaveBeenLastCalledWith({ label: "Shop", settings: { device: peer.id, user: "shop", path: "" } });
});
