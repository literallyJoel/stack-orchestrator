import { Card, CardContent, CardHeader, CardTitle } from "/sdk/bandstand/card.js";
import { useUnanswered } from "./hooks.js";

/** Every card draws the same chrome: a title, an optional control beside it, and its content. */
export function Panel({ title, action, children }) {
  return (
    <Card size="sm" className="dashboard-panel">
      <CardHeader>
        <div className="flex min-h-6 flex-wrap items-center justify-between gap-x-2 gap-y-1">
          <CardTitle>{title}</CardTitle>
          {action}
        </div>
      </CardHeader>
      <CardContent className="@container grid grid-cols-1 gap-3">{children}</CardContent>
    </Card>
  );
}

/** Says a card's data has not arrived, and after a while that the server may not be answering. */
export function Waiting({ value, text = "Loading…" }) {
  const late = useUnanswered(value);
  return late ? (
    <p role="alert" className="text-destructive">Can't reach the server. Trying again…</p>
  ) : (
    <p role="status" className="text-muted-foreground">{text}</p>
  );
}

/** A card of one list or measurement that may not have arrived: its content once it has. */
export function Loaded({ title, value, action, text, children }) {
  return (
    <Panel title={title} action={action}>
      {value === undefined ? <Waiting value={value} text={text} /> : children}
    </Panel>
  );
}

export const Empty = ({ children }) => <p className="text-muted-foreground">{children}</p>;

export const mono = "font-mono text-[0.95em]";
