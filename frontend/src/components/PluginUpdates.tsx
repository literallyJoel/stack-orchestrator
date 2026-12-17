import { useContext } from "react";
import { useUpdateDismissal } from "@/lib/appUpdates";
import { parseJSONPreference, stringList } from "@/lib/preferences";
import { CheckCircle2, Puzzle, RefreshCw } from "lucide-react";
import type { PluginUpdates } from "@/lib/pluginUpdates";
import { ServerContext } from "@/lib/serverConnection";
import { Button } from "@/components/ui/button";
import { SettingsSection } from "@/components/ui/settings-section";
import { PluginsSettings } from "./PluginsSettings";
import { RailNotice } from "./RailNotice";

export function PluginUpdateCount({ count }: { count: number }) {
  if (!count) return null;
  const label = count === 1 ? "1 plugin update available" : `${count} plugin updates available`;
  return <span className="plugin-update-count" title={label} aria-label={label}>{count}</span>;
}

/** Dismiss only these releases on this connection. The counts in Settings stay visible. */
export function PluginUpdateNotice({ updates, onReview }: { updates: PluginUpdates; onReview: () => void }) {
  const connection = useContext(ServerContext);
  const key = `plugin-updates-dismissed:${connection.target.id}`;
  const [saved, dismissVersions] = useUpdateDismissal(key);
  const dismissed = new Set(stringList(parseJSONPreference(saved)));
  const entries = updates.groups.flatMap(({ desktop, updates }) => updates.map(({ plugin, offer }) => ({
    id: JSON.stringify([desktop, plugin.id, offer.version]),
    name: plugin.name,
  })));
  if (entries.every(({ id }) => dismissed.has(id))) return null;

  const dismiss = () => dismissVersions(JSON.stringify(entries.map(({ id }) => id)));
  const names = entries.map(({ name }) => name).join(", ");
  return (
    <RailNotice icon={<Puzzle size={14} />} title={entries.length === 1 ? "Plugin update" : "Plugin updates"}
      detail={<span title={names}>{names}</span>} dismissLabel="Dismiss these plugin updates" onDismiss={dismiss}>
      <Button size="sm" onClick={onReview}>Review {entries.length === 1 ? "update" : `${entries.length} updates`}</Button>
    </RailNotice>
  );
}

/** The update view uses the same confirmations, release notes and restart reminders as Plugins. */
export function PluginUpdateSettings({ updates }: { updates: PluginUpdates }) {
  const connection = useContext(ServerContext);
  const { groups, count } = updates;
  if (!groups.length) return null;
  const checking = groups.some(({ offers, plugins }) => offers.loading || plugins.loading);
  const failed = groups.some(({ offers, plugins }) => offers.error || plugins.error);
  return (
    <SettingsSection title="Plugin updates" icon={Puzzle} accent="purple" action={
      <Button size="sm" variant="outline" disabled={checking} onClick={() => groups.forEach((group) => group.check())}>
        <RefreshCw aria-hidden="true" className={checking ? "animate-spin" : undefined} />
        {checking ? "Checking…" : "Check for plugin updates"}
      </Button>
    }>
      <div className="grid gap-4">
        {groups.map((group) => {
          const error = group.plugins.error ?? group.offers.error;
          if (!error && !group.updates.length) return null;
          const where = group.desktop ? "In this app" : connection.local ? "Local server" : `On ${connection.label}`;
          return (
            <div key={where} role="group" aria-label={where} className="grid gap-3">
              <p className="border-b border-border pb-1.5 text-sm font-bold">{where}</p>
              <PluginsSettings group={group} updatesOnly />
            </div>
          );
        })}
        {!count && !failed && <p role="status" className="flex items-center gap-1.5 text-sm text-muted-foreground">
          {checking ? "Checking installed plugins…" : <><CheckCircle2 size={16} aria-hidden="true" />All plugins are up to date.</>}
        </p>}
      </div>
    </SettingsSection>
  );
}
