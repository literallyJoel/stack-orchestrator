import { useId, useState, type ReactNode } from "react";
import { Check, ChevronRight, FolderOpen, Layers, Monitor, Moon, Palette, Settings2, Sun, type LucideIcon } from "lucide-react";
import { api, type SettingsView, type Stack } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { useMediaQuery, widePanelQuery } from "@/lib/useMediaQuery";
import type { ThemePreference } from "@/lib/theme";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { ConfirmButton } from "./ConfirmButton";
import { StackDialog } from "./StackDialog";
import { WorkspaceControl } from "./WorkspaceControl";

const categories = [
  { id: "appearance", label: "Appearance", icon: Palette },
  { id: "workspace", label: "Workspace", icon: FolderOpen },
];

const themeOptions = [
  { value: "system", label: "System", icon: Monitor },
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
] as const;

export default function SettingsPanel({ settings, theme, onThemeChange }: {
  settings: SettingsView;
  theme: ThemePreference;
  onThemeChange: (theme: ThemePreference) => void;
}) {
  const wide = useMediaQuery(widePanelQuery);
  const [visited, setVisited] = useState(() => new Set(["appearance"]));

  return (
    <div className="settings-workspace">
      <header className="surface settings-heading">
        <span className="settings-mark" aria-hidden="true"><Settings2 size={24} /></span>
        <h1 className="page-title">Settings</h1>
      </header>

      <Tabs
        className="settings-layout"
        orientation={wide ? "vertical" : "horizontal"}
        defaultValue="appearance"
        onValueChange={(value) => setVisited((before) => before.has(value) ? before : new Set([...before, value]))}
      >
        <TabsList className="surface settings-navigation" aria-label="Settings sections">
          {categories.map(({ id, label, icon: Icon }) => (
            <TabsTrigger key={id} value={id} data-category={id} className="settings-tab">
              <span className="settings-tab-icon"><Icon size={17} aria-hidden="true" /></span>
              {label}
              <ChevronRight size={15} className="settings-tab-arrow" aria-hidden="true" />
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="appearance" className="settings-content" keepMounted>
          <SettingsSection title="Theme" description="System follows your device’s appearance." icon={Palette} category="appearance">
            <ThemeChoices theme={theme} onChange={onThemeChange} />
          </SettingsSection>
        </TabsContent>
        <TabsContent value="workspace" className="settings-content" keepMounted={visited.has("workspace")}>
          <WorkspaceSettings key={settings.workspaceRoot} settings={settings} />
        </TabsContent>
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

function WorkspaceSettings({ settings }: { settings: SettingsView }) {
  const { perform, onChanged } = useActions();
  const change = async (request: Promise<unknown>) => {
    if (await perform(request)) onChanged();
  };

  return (
    <>
      <SettingsSection title="Workspace folder" description="The folder that contains your Git repositories." icon={FolderOpen} category="workspace">
        <div className="settings-workspace-folder"><WorkspaceControl root={settings.workspaceRoot} /></div>
      </SettingsSection>
      <SettingsSection
        title="Stacks"
        description="Choose which Compose stack the Stack tab runs."
        icon={Layers}
        category="workspace"
        action={<StackDialog trigger="Add stack" onSaved={onChanged} />}
      >
        {settings.stacks.length > 0 ? (
          <ul className="settings-stack-list" role="list">
            {settings.stacks.map((stack) => (
              <StackRow key={stack.id} stack={stack} active={stack.id === settings.activeStackId} change={change} onChanged={onChanged} />
            ))}
          </ul>
        ) : <p className="text-sm text-muted-foreground">No stacks yet.</p>}
      </SettingsSection>
    </>
  );
}

function SettingsSection({ title, description, icon: Icon, category, action, children }: {
  title: string;
  description: string;
  icon: LucideIcon;
  category: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  const heading = useId();
  return (
    <section className="surface settings-section" data-category={category} aria-labelledby={heading}>
      <header className="settings-section-header">
        <span className="settings-section-icon"><Icon size={19} aria-hidden="true" /></span>
        <div className="settings-section-intro">
          <h2 id={heading} className="section-title">{title}</h2>
          <p className="text-sm text-muted-foreground">{description}</p>
        </div>
        {action && <div className="settings-section-action">{action}</div>}
      </header>
      <div className="settings-section-body">{children}</div>
    </section>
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
        {!active && (
          <Button size="sm" variant="outline" onClick={() => change(api.setActiveStack(stack.id))}>
            Make active
          </Button>
        )}
        <StackDialog initial={stack} trigger="Edit" onSaved={onChanged} />
        <ConfirmButton
          label="Delete"
          title={`Delete ${stack.name}?`}
          description="This removes the stack from Stack Orchestrator. Containers and compose files are not touched."
          confirmLabel="Delete"
          confirmVariant="destructive"
          onConfirm={() => change(api.deleteStack(stack.id))}
        />
      </div>
    </li>
  );
}
