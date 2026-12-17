import { DashboardCards, useAttention, useStacksOverview, useStats } from "@stack-orchestrator/ui-sdk";
import { AttentionCard } from "./Attention.jsx";
import { HostCard, JobsCard, MonitoredHost } from "./cards.jsx";
import { DiskCard } from "./Disk.jsx";
import { EndpointsCard } from "./Endpoints.jsx";
import { HistoryCard } from "./History.jsx";
import { Empty, Panel } from "./parts.jsx";
import { RunningCard } from "./Running.jsx";
import { ServicesCard, useServiceRows } from "./Services.jsx";
import { StacksCard } from "./Stacks.jsx";
import { TimelineCard } from "./Timeline.jsx";
import "./style.css";

function DockerUnavailable({ title }) {
  return <Panel title={title}><Empty>Unavailable while Docker can’t be reached.</Empty></Panel>;
}

// The dashboard page. The built-in cards come first, then the cards other
// plugins add to the dashboard.card slot, in one grid that the viewer arranges
// (DashboardCards keeps their layout and offers Customise and Display mode).
// Each card has a stable key, which the layout is saved under. Every card only
// reads or hides its action behind can(), so the page works in the web
// plugin's dashboard-only mode.
export default function Dashboard() {
  const snapshot = useStats();
  const stacks = useStacksOverview();
  const items = useAttention();
  // When Docker fails, the monitor returns empty lists and the live sample stops.
  const dockerUnavailable = items?.some((item) => item.kind === "docker-unreachable");
  const alerts = dockerUnavailable ? items.filter((item) => item.kind !== "docker-space") : items;
  const active = stacks?.find((stack) => stack.active);
  const id = !dockerUnavailable && snapshot ? snapshot.stackId : active?.id ?? (stacks ? "" : undefined);
  const name = stacks?.find((stack) => stack.id === id)?.name || id;
  const rows = useServiceRows(snapshot?.stackId === id ? snapshot?.containers : undefined, id);
  const cards = [
    { key: "attention", title: "Needs attention", columns: 2, children: <AttentionCard items={alerts} /> },
    { key: "host", title: "Host", children: dockerUnavailable ? <MonitoredHost /> : <HostCard host={snapshot?.host} /> },
    { key: "stacks", title: "All stacks", children: <StacksCard stacks={stacks} activeStackId={id} activeRows={rows} dockerUnavailable={dockerUnavailable} /> },
    { key: "endpoints", title: "Endpoints", needsStack: true, children: <EndpointsCard stackId={id} dockerUnavailable={dockerUnavailable} /> },
    { key: "disk", title: "Docker disk use", children: dockerUnavailable ? <DockerUnavailable title="Docker disk use" /> : <DiskCard /> },
    { key: "services", title: "Services", columns: 2, needsStack: true, children: dockerUnavailable ? <DockerUnavailable title="Services" /> : <ServicesCard rows={rows} /> },
    { key: "history", title: "History", columns: 2, children: <HistoryCard stackId={id} /> },
    { key: "running", title: "What's running", needsStack: true, children: <RunningCard stackId={id} /> },
    { key: "jobs", title: "Recent jobs", children: <JobsCard /> },
    { key: "activity", title: "Activity", children: <TimelineCard /> },
  ];
  if (id === "") {
    return <DashboardCards stack={null} cards={cards.filter((card) => !card.needsStack)} />;
  }
  return <DashboardCards stack={id ? { id, name, active: true } : undefined} cards={cards} />;
}
