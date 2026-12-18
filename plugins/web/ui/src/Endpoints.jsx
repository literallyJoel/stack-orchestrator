import { can, useEndpoints } from "@stack-orchestrator/ui-sdk";
import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { ProbeBars } from "./charts.jsx";
import { ago, daysUntil, plural } from "@stack-orchestrator/plugin-ui/format.js";
import { useNow } from "./hooks.js";
import { Empty, Loaded, mono } from "./parts.jsx";

/** A certificate with fewer days than this left is a warning. */
export const certWarnDays = 14;

/** How a certificate stands: its days left, and whether that is a warning (under 14 days) or past. */
export function certState(expiresAt, now = Date.now()) {
  const days = daysUntil(expiresAt, now);
  if (days === undefined) return undefined;
  if (days < 0) return { tone: "destructive", text: "Certificate expired" };
  if (days < certWarnDays) {
    return { tone: "warning", text: days === 0 ? "Certificate expires today" : `Certificate expires in ${plural(days, "day")}` };
  }
  return { tone: undefined, text: `Certificate valid for ${plural(days, "day")}` };
}

function Status({ endpoint, probing }) {
  if (!probing) return <StatusBadge tone="neutral">Not probing</StatusBadge>;
  if (!endpoint.checked) return <StatusBadge tone="neutral">Checking…</StatusBadge>;
  return endpoint.up ? <StatusBadge tone="positive">Up</StatusBadge> : <StatusBadge tone="destructive">Down</StatusBadge>;
}

function Endpoint({ endpoint, probing, now }) {
  const cert = probing && endpoint.certExpiresAt ? certState(endpoint.certExpiresAt, now) : undefined;
  return (
    <li className="grid grid-cols-1 gap-1 border-t border-border pt-2 first:border-t-0 first:pt-0" data-endpoint={endpoint.id}>
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2">
          <span className="font-medium">{endpoint.name}</span>
          {endpoint.service && endpoint.service !== endpoint.name && <span className="text-muted-foreground">{endpoint.service}</span>}
        </div>
        <Status endpoint={endpoint} probing={probing} />
      </div>
      <span className={`${mono} min-w-0 truncate text-muted-foreground`} title={endpoint.url}>{endpoint.url}</span>
      {probing && endpoint.checked && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 tabular-nums">
          <span>{endpoint.statusCode ? `HTTP ${endpoint.statusCode}` : "No answer"}</span>
          {endpoint.up && <span>{endpoint.latencyMs} ms</span>}
          {endpoint.uptimePercent !== null && (
            <span className="text-muted-foreground">{Math.round(endpoint.uptimePercent * 10) / 10}% up</span>
          )}
          <div className="ml-auto min-w-12 max-w-30 flex-1"><ProbeBars recent={endpoint.recent} /></div>
        </div>
      )}
      {probing && !endpoint.up && endpoint.checked && (
        <span className="text-destructive">
          {endpoint.error ? `${endpoint.error[0].toUpperCase()}${endpoint.error.slice(1)}` : "Unexpected status"}
          {endpoint.consecutiveFailures > 1 && ` · ${plural(endpoint.consecutiveFailures, "check")} in a row`}
          {endpoint.since && ` · since ${ago(endpoint.since, now)}`}
        </span>
      )}
      {cert && (
        cert.tone ? <span><StatusBadge tone={cert.tone}>{cert.text}</StatusBadge></span> : <span className="text-muted-foreground">{cert.text}</span>
      )}
    </li>
  );
}

/** The stack's HTTP endpoints, as the server probes them. */
export function EndpointsCard({ stackId, dockerUnavailable }) {
  const report = useEndpoints(stackId);
  const now = useNow();
  const probing = !dockerUnavailable && report?.probing;
  return (
    <Loaded title="Endpoints" value={report}>
      {report && report.endpoints.length === 0 ? (
        <Empty>
          No endpoints found. Published ports and Traefik labels are checked when the stack runs.
          {can("SettingsService.SaveStack") && " To add one, list its URL under Endpoints in the stack's settings."}
        </Empty>
      ) : report && (
        <>
          {!probing && (
            <p className="m-0 text-muted-foreground" role="status">
              {dockerUnavailable ? "Probes paused while Docker can’t be reached." : "Not probing: the stack has no container running."}
            </p>
          )}
          <ul className="dashboard-list m-0 grid grid-cols-1 list-none gap-2 p-0">
            {report.endpoints.map((endpoint) => (
              <Endpoint key={endpoint.id} endpoint={endpoint} probing={probing} now={now} />
            ))}
          </ul>
        </>
      )}
    </Loaded>
  );
}
