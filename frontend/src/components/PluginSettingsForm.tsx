import { useId, useState } from "react";
import { RotateCw } from "lucide-react";
import type { PluginInfo } from "@/lib/api";
import { pluginsFor, type PluginTarget } from "@/lib/pluginTargets";
import { errorMessage } from "@/lib/format";
import { useAsync } from "@/lib/useAsync";
import { useRestarts } from "@/lib/restarts";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { ListInput } from "./ListInput";
import { NeedsNote } from "./PluginNames";
import { Select } from "./Select";

type Property = {
  type?: string;
  title?: string;
  description?: string;
  enum?: string[];
  writeOnly?: boolean;
  target?: PluginTarget;
  items?: { type?: string };
  /** The heading the field is listed under. */
  group?: string;
  /** A boolean setting the field is shown only while it is on. */
  when?: string;
  /** What must restart for a change to apply: the plugin, or the app, which loads plugins' UI as it connects. */
  restart?: "plugin" | "app";
  /** The plugin's feature the field belongs to: while it is off, the form says what it needs in place of the field. */
  feature?: string;
};
const formTypes = ["string", "number", "integer", "boolean"];
const isList = (p: Property) => p.type === "array" && p.items?.type === "string";
const secretHidden = "[hidden]";

/** The plugin's settings the generic form can draw, in the manifest's order. */
export function formFields(plugin: PluginInfo, target: PluginTarget): [string, Property][] {
  return Object.entries((plugin.settings as { properties?: Record<string, Property> } | null)?.properties ?? {})
    .filter(([, p]) => !p.target || p.target === target)
    .filter(([, p]) => (p.type && formTypes.includes(p.type)) || isList(p));
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

type SettingsFieldsProps = {
  group: PluginTarget;
  plugin: PluginInfo;
  fields: [string, Property][];
};

export function SettingsFields({ group, plugin, fields }: SettingsFieldsProps) {
  const pluginApi = pluginsFor(group);
  const restarts = useRestarts();
  const stored = useAsync(() => pluginApi.settings(plugin.id));
  const [edits, setEdits] = useState<Record<string, unknown>>({});
  // Text typed into a list field but not added yet: it is a change too, and leaving the field adds it.
  const [drafts, setDrafts] = useState<Record<string, boolean>>({});
  // Discarding draws the fields afresh, which clears text typed into them.
  const [generation, setGeneration] = useState(0);
  const [status, setStatus] = useState<{ error?: string; saved?: boolean; saving?: boolean }>({});
  if (!stored.data) return stored.error ? <p role="alert" className="text-sm text-destructive">{stored.error}</p> : null;

  // Stored values, with the edits over them. An untouched secret goes back as "[hidden]".
  const values: Record<string, unknown> = { ...stored.data, ...edits };
  const changed = fields.filter(([key]) => key in edits && !same(edits[key], stored.data?.[key]));
  const dirty = changed.length > 0 || Object.values(drafts).some(Boolean);
  const set = (key: string, value: unknown) => {
    setEdits((before) => ({ ...before, [key]: value }));
    setStatus({});
  };
  const save = async () => {
    setStatus({ saving: true });
    try {
      await pluginApi.setSettings(plugin.id, values);
      if (plugin.enabled) {
        for (const [, p] of changed) {
          if (p.restart === "plugin") restarts.add({ kind: "plugin", group, plugin: plugin.id, name: plugin.name });
          if (p.restart === "app") restarts.add({ kind: "app", plugin: plugin.id, name: plugin.name });
        }
      }
      setEdits({});
      setDrafts({});
      setStatus({ saved: true });
      stored.reload();
    } catch (e) {
      setStatus({ error: errorMessage(e) });
    }
  };

  const featureOf = (p: Property) => plugin.features.find((f) => f.id === p.feature);
  // Fields in groups, in the order each group first appears; ungrouped fields come first.
  const groups = new Map<string, [string, Property][]>();
  for (const field of fields) {
    if (field[1].when && values[field[1].when] !== true) continue;
    const name = field[1].group ?? "";
    groups.set(name, [...(groups.get(name) ?? []), field]);
  }
  const ordered = [...groups].sort(([a], [b]) => Number(a !== "") - Number(b !== ""));

  return (
    <form className="plugin-settings-form" onSubmit={(e) => { e.preventDefault(); void save(); }}>
      {ordered.map(([name, members]) => (
        <fieldset key={name} className="plugin-settings-group">
          {name && <legend className="plugin-settings-legend">{name}</legend>}
          {members.map(([key, p]) => {
            const missing = featureOf(p)?.missing ?? [];
            // A field whose feature is off says what it needs in its place.
            if (missing.length > 0) {
              return (
                <p key={key} className="plugin-setting text-xs text-muted-foreground">
                  <span className="font-medium text-foreground">{p.title ?? key}</span>{" "}
                  <NeedsNote plugins={missing.map((m) => m.plugin)} />
                </p>
              );
            }
            return (
              <SettingField key={`${key}-${generation}`} name={key} property={p} value={values[key]} onChange={(value) => set(key, value)}
                hasSecret={p.writeOnly && stored.data?.[key] === secretHidden}
                onDraftChange={(draft) => setDrafts((before) => before[key] === (draft !== "") ? before : { ...before, [key]: draft !== "" })} />
            );
          })}
        </fieldset>
      ))}
      <div className="plugin-settings-actions">
        <Button type="submit" size="sm" disabled={!dirty || status.saving}>{status.saving ? "Saving…" : "Save"}</Button>
        {dirty && <Button type="button" size="sm" variant="ghost" onClick={() => { setEdits({}); setDrafts({}); setGeneration((n) => n + 1); setStatus({}); }}>Discard</Button>}
        {dirty && <span className="text-xs text-muted-foreground">Unsaved changes</span>}
        {status.saved && <span role="status" className="text-xs text-muted-foreground">Saved</span>}
        {status.error && <span role="alert" className="text-xs text-destructive">{status.error}</span>}
      </div>
    </form>
  );
}

function RestartNote({ restart }: { restart?: Property["restart"] }) {
  if (!restart) return null;
  const text = restart === "app" ? "Applies when the app restarts" : "Applies when the plugin restarts";
  return (
    <span className="plugin-setting-restart" role="img" aria-label={text} title={text}>
      <RotateCw size={10} aria-hidden="true" />
    </span>
  );
}

function SettingField({ name, property: p, value, hasSecret, onChange, onDraftChange }: {
  name: string;
  property: Property;
  value: unknown;
  hasSecret?: boolean;
  onChange: (value: unknown) => void;
  onDraftChange?: (draft: string) => void;
}) {
  const id = useId();
  const label = p.title ?? name;
  const hintId = `${id}-hint`;
  const hint = p.description && <p id={hintId} className="text-xs text-muted-foreground">{p.description}</p>;
  if (p.type === "boolean") {
    return (
      <div className="plugin-setting plugin-setting-switch">
        <div className="grid gap-0.5">
          <span className="plugin-setting-label"><Label htmlFor={id}>{label}</Label><RestartNote restart={p.restart} /></span>
          {hint}
        </div>
        <Switch id={id} checked={value === true} onCheckedChange={onChange} aria-describedby={p.description ? hintId : undefined} />
      </div>
    );
  }
  const stored = hasSecret && value === secretHidden;
  const clearing = hasSecret && value === "";
  const text = !stored && (typeof value === "string" || typeof value === "number") ? String(value) : "";
  const numeric = p.type === "number" || p.type === "integer";
  return (
    <div className="plugin-setting">
      <span className="plugin-setting-label">
        <Label htmlFor={id}>{label}</Label><RestartNote restart={p.restart} />
        {hasSecret && (
          <Button type="button" size="sm" variant="ghost" className="ms-auto"
            aria-label={`${clearing ? "Undo clearing" : "Clear"} ${label}`}
            onClick={() => onChange(clearing ? secretHidden : "")}>
            {clearing ? "Undo" : "Clear"}
          </Button>
        )}
      </span>
      {isList(p) ? (
        <ListInput id={id} value={Array.isArray(value) ? value.filter((v): v is string => typeof v === "string") : []} onChange={onChange}
          onDraftChange={onDraftChange} placeholder="Type and press Enter" aria-describedby={p.description ? hintId : undefined} />
      ) : p.enum ? (
        <Select value={text} onChange={onChange} id={id}>
          {p.enum.map((option) => <option key={option} value={option}>{option}</option>)}
        </Select>
      ) : (
        <Input
          id={id}
          className={numeric ? "w-32" : undefined}
          type={p.writeOnly ? "password" : numeric ? "number" : "text"}
          autoComplete={p.writeOnly ? "off" : undefined}
          placeholder={clearing ? "Will be cleared when you save." : stored ? "Stored. Type to replace it." : undefined}
          aria-describedby={p.description ? hintId : undefined}
          value={text}
          onChange={(e) => {
            const next = e.target.value;
            // Erasing an unfinished replacement must not delete a stored key.
            if (hasSecret && !next) onChange(secretHidden);
            else onChange(numeric ? (next === "" ? undefined : Number(next)) : next);
          }}
        />
      )}
      {hint}
    </div>
  );
}
