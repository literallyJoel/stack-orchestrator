import { Card, CardContent, CardHeader, CardTitle } from "/sdk/bandstand/card.js";
import { useDeploy } from "./hooks.js";
import { RollbackButton, RolloutView, versionOf, when } from "./parts.jsx";
import "./style.css";

/** The dashboard.card placement: the active stack's rollout status and Rollback. */
export default function DashboardCard({ stack }) {
  const { data: status, error, reload } = useDeploy("deploy.Status", stack.id);
  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle>Deployment</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {!status ? (
          <p className={error ? "text-destructive" : "text-muted-foreground"}>{error ?? "Loading…"}</p>
        ) : (
          <>
            {status.running && <RolloutView stackId={stack.id} rollout={status.running} />}
            {status.current ? (
              <div className="flex items-center justify-between gap-2">
                <div className="flex min-w-0 flex-col">
                  <span className="truncate" title={versionOf(status.current)}>{versionOf(status.current)}</span>
                  <span className="text-muted-foreground">{when(status.current.endedAt)}</span>
                </div>
                <RollbackButton stackId={stack.id} status={status} onDone={reload} />
              </div>
            ) : (
              !status.running && <p className="text-muted-foreground">Nothing has been deployed yet.</p>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}
