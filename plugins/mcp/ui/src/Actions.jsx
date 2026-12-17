import { Badge } from "/sdk/bandstand/badge.js";
import { Switch } from "/sdk/bandstand/switch.js";
import { TONE } from "./parts.jsx";

/** The tools that change things, each with its badge and whether it asks first. */
export function Actions({ actions, disabled, onAsk }) {
  return (
    <ul className="divide-y overflow-hidden rounded-md border">
      {actions.map((a) => (
        <li key={a.name} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
          <div className="flex min-w-0 flex-1 basis-60 flex-col gap-0.5">
            <span className="font-mono text-xs">{a.name}</span>
            <span className="text-xs text-muted-foreground">{a.description}</span>
          </div>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <Badge className={a.interrupts ? TONE.amber : TONE.blue}>
              {a.interrupts ? "Interrupts your work" : "Changes state"}
            </Badge>
            {onAsk ? <label className="flex items-center gap-2 text-xs text-muted-foreground">
              Ask first
              <Switch
                size="sm"
                checked={a.ask}
                disabled={disabled}
                aria-label={`Ask before ${a.name}`}
                onCheckedChange={(v) => onAsk(a.name, v)}
              />
            </label> : <span>{a.ask ? "Ask first" : "Allowed"}</span>}
          </div>
        </li>
      ))}
    </ul>
  );
}
