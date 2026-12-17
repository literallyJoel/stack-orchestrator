import { PluginSlot } from "@stack-orchestrator/ui-sdk";
import { Card, CardContent, CardHeader, CardTitle } from "/sdk/bandstand/card.js";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "/sdk/bandstand/table.js";
import { useDeploy } from "./hooks.js";
import { OutcomeBadge, RollbackButton, RolloutView, versionOf, when } from "./parts.jsx";
import "./style.css";

function StackDeployments({ stack, reload }) {
  const { status, history } = stack;
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center justify-between gap-2">
          <span className="wrap-anywhere">{stack.name}</span>
          <RollbackButton stackId={stack.id} status={status} onDone={reload} />
        </CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        <p className="wrap-anywhere text-muted-foreground">
          {status.current ? `Last deployed ${versionOf(status.current)} on ${when(status.current.endedAt)}.` : "Nothing has been deployed yet."}
        </p>
        {status.current && <PluginSlot name="deploy.rolloutPreview" props={{ stack: stack.id, gitRef: "" }} />}
        {status.running && <RolloutView stackId={stack.id} rollout={status.running} />}
        {history.length > 0 && (
          <Table containerClassName="deployment-history">
            <TableHeader>
              <TableRow>
                <TableHead>Version</TableHead>
                <TableHead>Kind</TableHead>
                <TableHead>Result</TableHead>
                <TableHead>Finished</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {history.map((r) => (
                <TableRow key={`${r.job}-${r.startedAt}`}>
                  <TableCell className="wrap-anywhere whitespace-normal font-medium">{versionOf(r)}</TableCell>
                  <TableCell className="text-muted-foreground">{r.kind}</TableCell>
                  <TableCell className="wrap-anywhere whitespace-normal">
                    <span className="flex flex-wrap items-center gap-2">
                      <OutcomeBadge status={r.status} />
                      {r.error && (r.status === "cancelled"
                        ? <details className="text-muted-foreground"><summary className="cursor-pointer">Details</summary>{r.error}</details>
                        : <span className="text-destructive">{r.error}</span>)}
                    </span>
                  </TableCell>
                  <TableCell>{when(r.endedAt)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}

/** The page placement: each stack's current version, its history and Rollback. */
export default function Deployments() {
  const { data: stacks, error, reload } = useDeploy("deploy.Overview");
  if (!stacks) return <p className={error ? "text-sm text-destructive" : "text-sm text-muted-foreground"}>{error ?? "Loading deployments…"}</p>;
  return (
    <div className="flex flex-col gap-4">
      {stacks.map((stack) => (
        <StackDeployments key={stack.id} stack={stack} reload={reload} />
      ))}
    </div>
  );
}
