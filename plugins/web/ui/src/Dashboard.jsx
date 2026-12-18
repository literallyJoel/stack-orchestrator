import { DashboardCards, useStacksOverview, useStats } from "@stack-orchestrator/ui-sdk";
import { AttentionCard } from "./Attention.jsx";
import { HostCard, JobsCard } from "./cards.jsx";
import { DiskCard } from "./Disk.jsx";
import { EndpointsCard } from "./Endpoints.jsx";
import { HistoryCard } from "./History.jsx";
import { RunningCard } from "./Running.jsx";
import { ServicesCard } from "./Services.jsx";
import { StacksCard } from "./Stacks.jsx";
import { TimelineCard } from "./Timeline.jsx";
import "./style.css";

// The dashboard page. The built-in cards come first, then the cards other
// plugins add to the dashboard.card slot, in one grid that the viewer arranges
// (DashboardCards keeps their layout and offers Customise and Display mode).
// Each card has a stable key, which the layout is saved under. Every card only
// reads or hides its action behind can(), so the page works in the web
// plugin's dashboard-only mode.
export default function Dashboard() {
  const snapshot = useStats();
  const stacks = useStacksOverview();
  const cards = [
    { key: "attention", title: "Needs attention", columns: 2, children: <AttentionCard /> },
    { key: "host", title: "Host", children: <HostCard host={snapshot?.host} /> },
    { key: "stacks", title: "All stacks", children: <StacksCard stacks={stacks} /> },
    { key: "services", title: "Services", columns: 2, children: <ServicesCard containers={snapshot?.containers} /> },
    { key: "history", title: "History", columns: 2, children: <HistoryCard /> },
    { key: "running", title: "What's running", children: <RunningCard /> },
    { key: "endpoints", title: "Endpoints", children: <EndpointsCard /> },
    { key: "disk", title: "Docker disk use", children: <DiskCard /> },
    { key: "jobs", title: "Recent jobs", children: <JobsCard /> },
    { key: "activity", title: "Activity", columns: 2, children: <TimelineCard /> },
  ];
  // The stack's name is the overview's; until it arrives, the ID stands in.
  const name = stacks?.find((stack) => stack.id === snapshot?.stackId)?.name || snapshot?.stackId;
  return <DashboardCards stack={snapshot && { id: snapshot.stackId, name, active: true }} cards={cards} />;
}
