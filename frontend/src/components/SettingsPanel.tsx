import { type Ref, useContext, useId, useState } from "react";
import { ArrowLeftRight, ArrowUpCircle, Bot, Check, ChevronRight, Code, Download, FolderOpen, Laptop, Layers, Monitor, Moon, PanelTop, Palette, Puzzle, Settings2, Sun } from "lucide-react";
import { toast } from "sonner";
import { api, type SettingsView, type Stack } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { ServerContext } from "@/lib/serverConnection";
import { useMediaQuery, widePanelQuery } from "@/lib/useMediaQuery";
import { useEditor } from "@/lib/editor";
import { errorMessage } from "@/lib/format";
import { cn } from "@/lib/utils";
import { can, capabilities, kind, openURL } from "@/lib/host";
import type { ThemePreference } from "@/lib/theme";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { SettingsSection } from "@/components/ui/settings-section";
import { Surface, surfaceClassName } from "@/components/ui/surface";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { ConfirmButton } from "./ConfirmButton";
import { GateOrder } from "./GateOrder";
import { StrategyPicker } from "./StrategyPicker";
import { StackDialog } from "./StackDialog";
import { WorkspaceControl } from "./WorkspaceControl";
import { PluginsSettings } from "./PluginsSettings";
import { PluginUpdateCount, PluginUpdateSettings } from "./PluginUpdates";
import type { PluginUpdates } from "@/lib/pluginUpdates";
import { AppUpdateSettings } from "./AppUpdate";
import { placementKey, usePlacements, type Placed } from "@/plugins/placements";
import { Placement, Slot } from "@/plugins/Slot";
import { accentOf, iconOf } from "@/lib/pluginIcons";
import { NavigationOrder, type NavigationProps } from "./NavigationOrder";

const categories = [
  { id: "appearance", label: "Appearance", icon: Palette },
  { id: "workspace", label: "Workspace", icon: FolderOpen },
  ...(capabilities.editor ? [{ id: "editor", label: "Editor", icon: Code }] : []),
  { id: "handoffs", label: "Handoffs", icon: ArrowLeftRight },
  { id: "agents", label: "Agents", icon: Bot },
  { id: "plugins", label: "Plugins", icon: Puzzle },
  { id: "updates", label: "Updates", icon: ArrowUpCircle },
];
const appCategories = new Set(categories.map((c) => c.id));

const themeOptions = [
  { value: "system", label: "System", icon: Monitor },
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
] as const;

export default function SettingsPanel({ settings, theme, onThemeChange, header, onHeaderChange, navigation,
  section, onSectionChange, pluginUpdates, updatesPanel, transportsOnly, onTransportsOnlyChange }: {
  transportsOnly: boolean;
  onTransportsOnlyChange: (enabled: boolean) => void;
  updatesPanel?: Ref<HTMLDivElement>;
  section: string;
  onSectionChange: (section: string) => void;
  pluginUpdates: PluginUpdates;
  settings: SettingsView;
  theme: ThemePreference;
  onThemeChange: (theme: ThemePreference) => void;
  /** The nav.header placement drawn instead of the app's header, or "". */
  header: string;
  onHeaderChange: (header: string) => void;
  /** The sidebar's tabs and how to reorder them; without it Settings offers no Navigation section. */
  navigation?: NavigationProps;
}) {
  const wide = useMediaQuery(widePanelQuery);
  const connection = useContext(ServerContext);
  // Connected to this computer's own server, both lists run here: name them by what they add to, not where.
  const local = connection.target.transport === "local";
  const [visited, setVisited] = useState(() => new Set([section]));
  const headers = usePlacements("nav.header");
  const sections = usePlacements("settings.section");
  // A section names an app category, or one of its own plugin's categories.
  const sectionsIn = (category: string, plugin?: string) =>
    sections.filter((s) => s.category === category && (appCategories.has(category) || s.plugin === plugin));
  const visibleCategories = categories.filter(({ id }) => {
    if (id === "agents" || id === "handoffs") return sectionsIn(id).length > 0;
    if (id === "updates") return capabilities.updates || pluginUpdates.groups.length > 0;
    return true;
  });
  const pluginCategories = usePlacements("settings.category").filter((c) => sectionsIn(c.id, c.plugin).length > 0);
  const hasSection = visibleCategories.some((c) => c.id === section) || pluginCategories.some((c) => placementKey(c) === section);

  return (
    <div className="settings-workspace">
      <Surface render={<header />} className="settings-heading">
        <span className="settings-mark" aria-hidden="true"><Settings2 size={24} /></span>
        <h1 className="page-title">Settings</h1>
      </Surface>

      <Tabs
        className="settings-layout"
        orientation={wide ? "vertical" : "horizontal"}
        value={hasSection ? section : "appearance"}
        onValueChange={(value) => {
          setVisited((before) => before.has(value) ? before : new Set([...before, value]));
          onSectionChange(value);
        }}
      >
        <TabsList className={cn(surfaceClassName, "settings-navigation")} aria-label="Settings sections">
          {visibleCategories.map(({ id, label, icon: Icon }) => (
            <TabsTrigger key={id} value={id} data-category={id} className="settings-tab">
              <span className="settings-tab-icon"><Icon size={17} aria-hidden="true" /></span>
              {label}
              {id === "updates" && <PluginUpdateCount count={pluginUpdates.count} />}
              <ChevronRight size={15} className="settings-tab-arrow" aria-hidden="true" />
            </TabsTrigger>
          ))}
          {pluginCategories.map((category) => (
            <TabsTrigger key={placementKey(category)} value={placementKey(category)} className="settings-tab"
              data-accent={accentOf(category.accent || "purple")}>
              <span className="settings-tab-icon">{(() => { const Icon = iconOf(category.icon); return <Icon size={17} aria-hidden="true" />; })()}</span>
              {category.label}
              <ChevronRight size={15} className="settings-tab-arrow" aria-hidden="true" />
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="appearance" className="settings-content" keepMounted>
          <SettingsSection title="Theme" description="System follows your device’s appearance." icon={Palette} accent="purple">
            <ThemeChoices theme={theme} onChange={onThemeChange} />
          </SettingsSection>
          {headers.length > 0 && (
            <SettingsSection title="Header" description="What the top of the sidebar shows." icon={PanelTop} accent="purple">
              <HeaderChoices headers={headers} header={header} onChange={onHeaderChange} />
            </SettingsSection>
          )}
          {navigation && <NavigationOrder {...navigation} />}
          <PluginSections placements={sectionsIn("appearance")} accent="purple" />
        </TabsContent>
        <TabsContent value="workspace" className="settings-content" keepMounted={visited.has("workspace")}>
          <WorkspaceSettings key={settings.workspaceRoot} settings={settings} />
          <PluginSections placements={sectionsIn("workspace")} accent="sun" />
        </TabsContent>
        <TabsContent value="editor" className="settings-content" keepMounted={visited.has("editor")}>
          <SettingsSection title="Code editor" description="The editor that Open in editor buttons use on this computer. For a server over SSH, it opens the folder on the server." icon={Code} accent="orange">
            <EditorChoices />
          </SettingsSection>
          <PluginSections placements={sectionsIn("editor")} accent="orange" />
        </TabsContent>
        <TabsContent value="handoffs" className="settings-content" keepMounted={visited.has("handoffs")}>
          <PluginSections placements={sectionsIn("handoffs")} accent="pink" />
        </TabsContent>
        <TabsContent value="agents" className="settings-content" keepMounted={visited.has("agents")}>
          <PluginSections placements={sectionsIn("agents")} accent="teal" />
        </TabsContent>
        <TabsContent value="plugins" className="settings-content" keepMounted={visited.has("plugins")}>
          {capabilities.transports && (
            <ToggleGroup aria-label="Filter plugins" variant="outline" spacing={0}
              value={[transportsOnly ? "transports" : "all"]}
              onValueChange={([value]) => { if (value) onTransportsOnlyChange(value === "transports"); }}>
              <ToggleGroupItem value="all">All plugins</ToggleGroupItem>
              <ToggleGroupItem value="transports">Transports</ToggleGroupItem>
            </ToggleGroup>
          )}
          <SettingsSection
            hidden={transportsOnly}
            title={local ? "Plugins" : `On ${connection.label}`}
            description={local
              ? "Features added to Stack Orchestrator, such as deployments and agent tools."
              : `Plugins installed on ${connection.label}, the server this app is connected to. They add features to its workspace.`}
            icon={Puzzle}
            accent="purple"
          >
            <PluginsSettings group={pluginUpdates.server} />
          </SettingsSection>
          {capabilities.transports && (
            <SettingsSection
              title={transportsOnly ? "Transports" : local ? "Desktop app plugins" : "In this app"}
              description={transportsOnly
                ? "Install and enable a transport here, then add a server from the server menu."
                : local
                ? "Plugins that add to the desktop app itself, such as connecting to other computers over SSH."
                : "Plugins that run in this app on this computer, such as how it connects to servers. They stay when you switch servers."}
              icon={Laptop}
              accent="teal"
            >
              <PluginsSettings group={pluginUpdates.client} server={pluginUpdates.server} transportsOnly={transportsOnly} />
            </SettingsSection>
          )}
        </TabsContent>
        <TabsContent ref={updatesPanel} value="updates" className="settings-content scroll-mt-6" keepMounted={visited.has("updates")}>
          <PluginUpdateSettings updates={pluginUpdates} />
          {capabilities.updates && (
            <SettingsSection title="Stack Orchestrator" icon={ArrowUpCircle} accent="sun">
              <AppUpdateSettings />
            </SettingsSection>
          )}
        </TabsContent>
        {pluginCategories.map((category) => (
          <TabsContent key={placementKey(category)} value={placementKey(category)} className="settings-content"
            keepMounted={visited.has(placementKey(category))}>
            <PluginSections placements={sectionsIn(category.id, category.plugin)} accent={accentOf(category.accent || "purple")} icon={iconOf(category.icon)} />
          </TabsContent>
        ))}
      </Tabs>
    </div>
  );
}

function ThemeChoices({ theme, onChange }: { theme: ThemePreference; onChange: (theme: ThemePreference) => void }) {
  const group = useId();
  return (
    <fieldset className="theme-choices">
      <legend className="sr-only">Theme</legend>
      {themeOptions.map(({ value, label, icon: Icon }) => (
        <label className="theme-option" key={value}>
          <input type="radio" className="sr-only" name={group} value={value} checked={theme === value} onChange={() => onChange(value)} />
          <span className="theme-preview" aria-hidden="true">
            {(value === "system" ? ["light", "dark"] : [value]).map((palette) => (
              <span className="theme-preview-palette" data-palette={palette} key={palette}>
                <span className="theme-preview-window" />
              </span>
            ))}
          </span>
          <span className="theme-option-label">
            <Icon size={16} aria-hidden="true" />
            {label}
            <Check className="theme-option-check" size={16} aria-hidden="true" />
          </span>
        </label>
      ))}
    </fieldset>
  );
}

function PluginSections({ placements, accent, icon = Puzzle }: {
  placements: Placed[];
  accent: React.ComponentProps<typeof SettingsSection>["accent"];
  icon?: React.ComponentProps<typeof SettingsSection>["icon"];
}) {
  return placements.map((p) => (
    <SettingsSection key={placementKey(p)} title={p.label} description={p.description} icon={icon} accent={accent}>
      <Placement placement={p} props={{}} />
    </SettingsSection>
  ));
}

function HeaderChoices({ headers, header, onChange }: { headers: Placed[]; header: string; onChange: (header: string) => void }) {
  const group = useId();
  const choices = [{ key: "", label: "Stack Orchestrator" }, ...headers.map((p) => ({ key: placementKey(p), label: p.label }))];
  return (
    <fieldset className="editor-choices">
      <legend className="sr-only">Header</legend>
      {choices.map(({ key, label }) => (
        <label className="editor-option" key={key}>
          <input type="radio" name={group} value={key} checked={header === key || (key === "" && !headers.some((p) => placementKey(p) === header))}
            onChange={() => onChange(key)} />
          <span className="editor-option-name">{label}</span>
        </label>
      ))}
    </fieldset>
  );
}

function EditorChoices() {
  const { choice, choose } = useEditor();
  const [error, setError] = useState<string | null>(null);
  if (!choice) return <p className="text-sm text-muted-foreground">Looking for editors…</p>;
  const group = "editor-choice";
  return (
    <div className="flex flex-col gap-3">
      <fieldset className="editor-choices">
        <legend className="sr-only">Code editor</legend>
        {choice.editors.map((editor) => (
          <label className="editor-option" key={editor.id}>
            <input
              type="radio"
              name={group}
              value={editor.id}
              checked={choice.selected.id === editor.id}
              onChange={() => {
                setError(null);
                choose(editor.id).catch((e: unknown) => setError(errorMessage(e)));
              }}
            />
            <span className="editor-option-name">{editor.name}</span>
            {editor.installed ? (
              <Badge variant="outline">Installed</Badge>
            ) : (
              <Button size="sm" variant="outline" onClick={(event) => {
                event.preventDefault();
                void openURL(editor.downloadUrl);
              }}>
                <Download aria-hidden="true" />Download
              </Button>
            )}
          </label>
        ))}
      </fieldset>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    </div>
  );
}

function WorkspaceSettings({ settings }: { settings: SettingsView }) {
  const { perform, onChanged } = useActions();
  const [includeAutomation, setIncludeAutomation] = useState(false);
  const [exporting, setExporting] = useState(false);
  const change = async (request: Promise<unknown>) => {
    if (await perform(request)) onChanged();
  };
  const exportSettings = async () => {
    setExporting(true);
    try {
      if (await api.exportSettings(includeAutomation)) toast.success("Settings exported");
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setExporting(false);
    }
  };

  return (
    <>
      <SettingsSection title="Workspace folder" description="The folder that contains your Git repositories." icon={FolderOpen} accent="sun">
        <div className="settings-workspace-folder">{can("SettingsService.SetWorkspaceRoot") ? <WorkspaceControl root={settings.workspaceRoot} /> : settings.workspaceRoot}</div>
      </SettingsSection>
      <SettingsSection
        title="Stacks"
        description="Choose which Compose stack the Stack tab runs."
        icon={Layers}
        accent="sun"
        action={can("SettingsService.SaveStack") && <StackDialog trigger="Add stack" onSaved={onChanged} />}
      >
        {settings.stacks.length > 0 ? (
          <ul className="settings-stack-list" role="list">
            {settings.stacks.map((stack) => (
              <StackRow key={stack.id} stack={stack} active={stack.id === settings.activeStackId} change={change} onChanged={onChanged} />
            ))}
          </ul>
        ) : <p className="text-sm text-muted-foreground">No stacks yet.</p>}
      </SettingsSection>
      {kind === "desktop" && can("SettingsService.ExportData") && (
        <SettingsSection
          title="Share settings"
          description="Save stack, overlay, check and tag settings as a JSON file."
          icon={Download}
          accent="sun"
        >
          <div className="grid gap-3">
            <p className="text-sm text-muted-foreground">
              The file includes repository and branch names. Agent setup, stored environment values and local app preferences stay private.
            </p>
            <div className="flex flex-wrap items-start justify-between gap-3">
              <label className="flex max-w-lg cursor-pointer items-start gap-2">
                <Checkbox className="mt-0.5" checked={includeAutomation} onCheckedChange={setIncludeAutomation} disabled={exporting} />
                <span className="grid gap-1">
                  <span className="text-sm font-bold">Include workspace automation</span>
                  <span className="text-xs text-muted-foreground">
                    Includes Compose hooks, check commands and fixes, and overlay steps. Review commands for embedded credentials or personal paths before sharing.
                  </span>
                </span>
              </label>
              <Button variant="outline" size="sm" onClick={exportSettings} disabled={exporting}>
                <Download aria-hidden="true" />{exporting ? "Exporting…" : "Export settings"}
              </Button>
            </div>
          </div>
        </SettingsSection>
      )}
    </>
  );
}

function StackRow({
  stack,
  active,
  change,
  onChanged,
}: {
  stack: Stack;
  active: boolean;
  change: (request: Promise<unknown>) => Promise<void>;
  onChanged: () => void;
}) {
  return (
    <li className="settings-stack-row" data-active={active || undefined}>
      <div className="grid min-w-0 gap-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-bold [overflow-wrap:anywhere]">{stack.name}</span>
          {active && <Badge className="settings-active-badge">Active</Badge>}
        </div>
        <span className="text-xs text-muted-foreground">
          {stack.composeFiles.length} Compose {stack.composeFiles.length === 1 ? "file" : "files"}
        </span>
      </div>
      <div className="flex flex-wrap gap-2">
        {!active && can("SettingsService.SetActiveStack") && (
          <Button size="sm" variant="outline" onClick={() => change(api.setActiveStack(stack.id))}>
            Make active
          </Button>
        )}
        {can("SettingsService.SaveStack") && <StackDialog initial={stack} trigger="Edit" onSaved={onChanged} />}
        {can("StackService.SetGateOrder") && <GateOrder stack={stack} onChanged={onChanged} />}
        {can("StackService.SetStrategy") && <StrategyPicker stack={stack} onChanged={onChanged} />}
        {can("SettingsService.DeleteStack") && (
          <ConfirmButton
            label="Delete"
            title={`Delete ${stack.name}?`}
            description="This removes the stack from Stack Orchestrator. Containers and compose files are not touched."
            confirmLabel="Delete"
            confirmVariant="destructive"
            onConfirm={() => change(api.deleteStack(stack.id))}
          />
        )}
        <Slot name="stack.actions" item={{ id: stack.id, name: stack.name, active }} />
      </div>
    </li>
  );
}
