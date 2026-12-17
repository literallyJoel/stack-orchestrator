import type { LucideIcon } from "lucide-react";
import {
  Activity, Bell, Bot, Box, Boxes, Bug, Calendar, ChartBar, Check, CircleDot, Cloud, Code, Cog, Container, Cpu,
  Database, FileText, FlaskConical, Folder, Gauge, GitBranch, GitMerge, Globe, HardDrive, History, House, KeyRound,
  Layers, LayoutDashboard, Link, List, Lock, Mail, MessageSquare, Monitor, Network, Package, Plug, Puzzle, Radio,
  Rocket, Route, Search, Send, Server, Settings, Shield, Sparkles, Terminal, Timer, Upload, Users, Workflow, Wrench, Zap,
} from "lucide-react";

/**
 * The icons a plugin's `icon` can name: Lucide icons by their kebab-case names,
 * the same list as `icon` in docs/plugins/manifest.schema.json (a test keeps
 * them equal). A fixed set, rather than lucide-react/dynamic, because that
 * builds one chunk per Lucide icon (about 1,900 files) into the app and the
 * web build, and a plugin author gains nothing from icons the schema could not
 * check or the app could not rely on.
 */
export const pluginIcons: Record<string, LucideIcon> = {
  activity: Activity, bell: Bell, bot: Bot, box: Box, boxes: Boxes, bug: Bug, calendar: Calendar, "chart-bar": ChartBar,
  check: Check, "circle-dot": CircleDot, cloud: Cloud, code: Code, cog: Cog, container: Container, cpu: Cpu,
  database: Database, "file-text": FileText, "flask-conical": FlaskConical, folder: Folder, gauge: Gauge,
  "git-branch": GitBranch, "git-merge": GitMerge, globe: Globe, "hard-drive": HardDrive, history: History, house: House,
  "key-round": KeyRound, layers: Layers, "layout-dashboard": LayoutDashboard, link: Link, list: List, lock: Lock,
  mail: Mail, "message-square": MessageSquare, monitor: Monitor, network: Network, package: Package, plug: Plug,
  puzzle: Puzzle, radio: Radio, rocket: Rocket, route: Route, search: Search, send: Send, server: Server,
  settings: Settings, shield: Shield, sparkles: Sparkles, terminal: Terminal, timer: Timer, upload: Upload,
  users: Users, workflow: Workflow, wrench: Wrench, zap: Zap,
};

/** The palette colours a plugin's `accent` can name: the core tabs' colours. */
export const pluginAccents = ["sun", "teal", "pink", "purple", "orange"] as const;
export type PluginAccent = (typeof pluginAccents)[number];

/** The accent a placement names, or sun (the app's default tab colour) for none or an unknown one. */
export const accentOf = (name: string | undefined): PluginAccent =>
  (pluginAccents as readonly string[]).includes(name ?? "") ? (name as PluginAccent) : "sun";

/** The icon a placement names, or a puzzle piece for none or one the app does not have. */
export const iconOf = (name: string | undefined): LucideIcon => (name && Object.prototype.hasOwnProperty.call(pluginIcons, name) ? pluginIcons[name] : Puzzle);

/** A plugin's icon, drawn at the size its container gives it. */
export function PluginIcon({ name, ...props }: { name?: string } & React.ComponentProps<LucideIcon>) {
  const Icon = iconOf(name);
  return <Icon aria-hidden="true" {...props} />;
}
