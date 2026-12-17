import { Badge } from "/sdk/bandstand/badge.js";
import { TONE } from "./parts.jsx";

const RESULTS = {
  ok: { label: "Done", tone: TONE.green },
  declined: { label: "Declined", tone: TONE.amber },
  failed: { label: "Failed", tone: TONE.red },
};

export function Audit({ entries }) {
  if (entries.length === 0) {
    return <p className="rounded-md border px-4 py-6 text-center text-sm text-muted-foreground">No agent has called yet.</p>;
  }
  return (
    <ol aria-label="Recent activity" tabIndex={0} className="max-h-72 divide-y overflow-auto rounded-md border text-xs [overflow-wrap:anywhere]">
      {entries.map((entry, i) => {
        const result = RESULTS[entry.result];
        const time = new Date(entry.time);
        return (
          <li key={i} className="grid gap-1 px-3 py-2 odd:bg-muted/30">
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <time dateTime={entry.time} className="tabular-nums text-muted-foreground" title={time.toLocaleString()}>
                {time.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" })}
              </time>
              {result && <Badge className={result.tone}>{result.label}</Badge>}
              <span className="font-mono font-medium">{entry.tool}</span>
              <span className="text-muted-foreground">{entry.client}</span>
            </div>
            {entry.summary && <p className="font-mono text-muted-foreground">{entry.summary}</p>}
            {(!result || entry.result === "failed") && <p>{entry.outcome}</p>}
          </li>
        );
      })}
    </ol>
  );
}
