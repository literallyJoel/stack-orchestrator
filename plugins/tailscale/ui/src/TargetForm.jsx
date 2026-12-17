import { useEffect, useId, useState } from "react";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";
import { Button } from "/sdk/bandstand/button.js";
import { Combobox, ComboboxContent, ComboboxEmpty, ComboboxInput, ComboboxItem, ComboboxList } from "/sdk/bandstand/combobox.js";
import { Input } from "/sdk/bandstand/input.js";
import { Label } from "/sdk/bandstand/label.js";
import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import "./style.css";

function DeviceStatus({ online }) {
  return <StatusBadge tone={online ? "positive" : "neutral"}>{online ? "Online" : "Offline"}</StatusBadge>;
}

function DeviceHint({ loading, error, selected, missing, empty }) {
  if (loading) return "Looking for devices…";
  if (error) return error;
  if (selected) return <><DeviceStatus online={selected.online} /> {selected.address}</>;
  if (missing) return "This device is missing from your tailnet. Check its SSH settings or choose another device.";
  if (empty) return "No devices found. Enable Tailscale SSH on the remote computer and check your tailnet’s SSH rules.";
  return "Only devices with Tailscale SSH enabled are listed.";
}

export default function TargetForm({ server, onChange }) {
  const id = useId();
  const { data, loading, error, reload } = useCall("tailscale.Devices");
  // A refresh can switch tailnets. Never offer devices from the previous one.
  const devices = loading || error ? [] : data ?? [];
  const [advanced, setAdvanced] = useState(Boolean(server.settings?.path));
  const [draft, setDraft] = useState({
    name: server.label ?? "", device: server.settings?.device ?? "",
    user: server.settings?.user ?? "", path: server.settings?.path ?? "",
  });
  const selected = devices.find((d) => d.id === draft.device);
  // A refresh can rename the selected device before the user saves the form.
  useEffect(() => {
    if (selected && server.settings?.device === selected.id && !draft.name.trim() && server.label !== selected.name) {
      onChange({ ...server, label: selected.name });
    }
  }, [selected, draft.name, server, onChange]);

  const update = (field, value) => {
    const next = { ...draft, [field]: value };
    setDraft(next);
    const label = next.name.trim() || devices.find((d) => d.id === next.device)?.name || server.label;
    onChange({ ...server, label, settings: { device: next.device, user: next.user.trim(), path: next.path.trim() } });
  };
  return (
    <>
      <div className="grid gap-1.5">
        <Label htmlFor={id + "-name"}>Name</Label>
        <Input id={id + "-name"} placeholder={selected?.name || "Development VPS"} value={draft.name} onChange={(e) => update("name", e.target.value)} />
      </div>
      <div className="grid min-w-0 gap-1.5">
        <div className="flex items-center justify-between gap-2">
          <Label htmlFor={id + "-device"}>Tailscale device</Label>
          <Button type="button" size="sm" variant="outline" disabled={loading} onClick={reload}>{loading ? "Checking…" : "Refresh"}</Button>
        </div>
        <Combobox items={devices} value={selected ?? null} required
          itemToStringLabel={(device) => device.name}
          itemToStringValue={(device) => device.id}
          isItemEqualToValue={(a, b) => a.id === b.id}
          onValueChange={(device) => update("device", device?.id ?? "")}>
          <ComboboxInput id={id + "-device"} title={selected?.name} aria-describedby={id + "-hint"}
            onKeyDown={(event) => {
              // With no highlighted result, Base UI lets Enter submit the previous selection.
              if (event.key === "Enter" && event.currentTarget.value !== selected?.name) event.preventDefault();
            }}
            placeholder={loading ? "Checking devices…" : draft.device && !selected ? "Device unavailable" : "Choose a device"} />
          <ComboboxContent data-plugin="tailscale">
            <ComboboxEmpty>{loading ? "Checking devices…" : "No matching devices."}</ComboboxEmpty>
            <ComboboxList>
              {(device) => (
                <ComboboxItem key={device.id} value={device} className="pr-7">
                  <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{device.name}</span>
                  <DeviceStatus online={device.online} />
                </ComboboxItem>
              )}
            </ComboboxList>
          </ComboboxContent>
        </Combobox>
        <p id={id + "-hint"} role={!loading && error ? "alert" : "status"} className="flex items-center gap-2 text-xs text-muted-foreground">
          <DeviceHint loading={loading} error={error} selected={selected} missing={!!draft.device} empty={!devices.length} />
        </p>
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor={id + "-user"}>Remote user</Label>
        <Input id={id + "-user"} value={draft.user} onChange={(e) => update("user", e.target.value)} placeholder="ubuntu"
          aria-describedby={id + "-user-hint"} required />
        <p id={id + "-user-hint"} className="text-xs text-muted-foreground">Use the account that runs the server. Tailscale may ask you to verify your identity in your browser.</p>
      </div>
      <details open={advanced} onToggle={(e) => setAdvanced(e.currentTarget.open)} className="text-sm">
        <summary className="cursor-pointer font-medium">Advanced</summary>
        <div className="mt-2 grid gap-1.5">
          <Label htmlFor={id + "-path"}>Server executable path</Label>
          <Input id={id + "-path"} value={draft.path} placeholder="/usr/local/bin/stack-orchestrator-server" onChange={(e) => update("path", e.target.value)}
            aria-describedby={id + "-path-hint"} />
          <p id={id + "-path-hint"} className="text-xs text-muted-foreground">Leave blank to use the server on the remote login shell’s PATH.</p>
        </div>
      </details>
    </>
  );
}
