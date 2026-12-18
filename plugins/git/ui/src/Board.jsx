import { useState } from "react";
import { can, ConfirmButton } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Card, CardContent, CardHeader, CardTitle } from "/sdk/bandstand/card.js";
import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "/sdk/bandstand/table.js";
import { ago, plural } from "@stack-orchestrator/plugin-ui/format.js";
import BranchSetAction from "./BranchSetAction.jsx";
import { PullRequestBadge, pullRequestOf } from "./PullRequests.jsx";
import Hygiene from "./Hygiene.jsx";
import PullRequestsCard from "./PullRequestsCard.jsx";
import { useOverview, usePullRequests, useStartJob } from "./hooks.js";
import "./style.css";

const filters = [
  { id: "all", label: "All" },
  { id: "dirty", label: "Dirty", matches: (c) => c.changed > 0 || c.conflicted > 0 },
  { id: "behind", label: "Behind", matches: (c) => c.behind > 0 },
  { id: "diverged", label: "Diverged", matches: (c) => c.ahead > 0 && c.behind > 0 },
];

/** One row per checkout; a repo that could not be read is one row with its error. */
function rowsOf(repos) {
  return repos.flatMap((repo) =>
    repo.error ? [{ key: repo.path, repo, error: repo.error }] : repo.checkouts.map((checkout) => ({ key: checkout.path, repo, checkout })),
  );
}

function Where({ checkout }) {
  if (!checkout || checkout.main) return null;
  const name = checkout.overlay ? `overlay ${checkout.overlay}` : checkout.path.split(/[\\/]/).pop();
  return <span className="block text-xs text-muted-foreground">{name}</span>;
}

function CheckoutRow({ repo, checkout, error, pulls }) {
  const last = checkout?.lastCommit;
  const pr = checkout?.branch && pullRequestOf(pulls, repo.name, checkout.branch);
  const problem = error || checkout.error;
  return (
    <TableRow>
      <TableCell>
        <span className="font-medium">{repo.name}</span>
        <Where checkout={checkout} />
      </TableCell>
      {problem ? (
        <TableCell colSpan={5} className="text-destructive">
          {problem}
        </TableCell>
      ) : checkout.missing ? (
        <TableCell colSpan={5} className="text-muted-foreground">
          {checkout.locked ? "Folder missing · Locked" : "Folder missing"}
        </TableCell>
      ) : (
        <>
          <TableCell>
            <span className="flex flex-wrap items-center gap-1.5">
              <span className="font-mono text-xs">{checkout.branch || "Detached"}</span>
              {checkout.upstreamGone && <StatusBadge tone="warning">Upstream gone</StatusBadge>}
              {pr && <PullRequestBadge pr={pr} />}
            </span>
          </TableCell>
          <TableCell>
            {checkout.changed > 0 ? plural(checkout.changed, "file") : ""}
            {checkout.conflicted > 0 && <span className="block text-destructive">{checkout.conflicted} conflicted</span>}
          </TableCell>
          <TableCell>{[checkout.ahead > 0 && `${checkout.ahead} ahead`, checkout.behind > 0 && `${checkout.behind} behind`].filter(Boolean).join(", ")}</TableCell>
          <TableCell>{checkout.main && repo.stashes > 0 ? plural(repo.stashes, "stash", "stashes") : ""}</TableCell>
          <TableCell>
            {last && (
              <span className="flex min-w-0 flex-col">
                <span>
                  <code className="font-mono text-xs text-muted-foreground">{last.hash.slice(0, 7)}</code> {last.subject}
                </span>
                <span className="text-xs text-muted-foreground">{ago(last.time)}</span>
              </span>
            )}
          </TableCell>
        </>
      )}
    </TableRow>
  );
}

function canAdvance({ checkout }) {
  return checkout?.main && checkout.behind > 0 && checkout.ahead === 0 && checkout.changed === 0 && checkout.conflicted === 0;
}

function BulkActions({ reload, rows }) {
  const fetchAll = useStartJob("git.FetchAll", { title: "Fetch all", description: "Fetched every repo with an origin" });
  const updateAll = useStartJob("git.UpdateAll", { title: "Fast-forward all", description: "Updated all eligible main checkouts" });
  const error = fetchAll.error || updateAll.error;
  const busy = fetchAll.busy || updateAll.busy;
  const ready = rows.filter(canAdvance).length;
  return (
    <div className="flex flex-col items-end gap-1">
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" variant="outline" onClick={reload}>
          Refresh
        </Button>
        {can("git.FetchAll") && (fetchAll.busy || rows.some(({ repo }) => repo.origin)) && (
          <Button size="sm" variant="outline" disabled={busy} onClick={() => void fetchAll.start()}>
            {fetchAll.busy ? "Fetching…" : "Fetch all"}
          </Button>
        )}
        {can("git.UpdateAll") && (updateAll.busy || ready > 0) && (
          <ConfirmButton
            label={updateAll.busy ? "Fast-forwarding…" : "Fast-forward all"}
            title={`Fast-forward ${plural(ready, "repo")}?`}
            description="This checks the whole workspace, including repos hidden by filters. Only clean main checkouts that are behind their upstream and have not diverged will advance."
            confirmLabel="Fast-forward"
            disabled={busy}
            onConfirm={() => void updateAll.start()}
          />
        )}
        <BranchSetAction />
      </div>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}

export default function Board() {
  const { data: repos, error, reload } = useOverview();
  const [revision, setRevision] = useState(0);
  const refresh = () => {
    reload();
    setRevision((n) => n + 1);
  };
  return (
    <div className="flex flex-col gap-4">
      <StatusBoard repos={repos} error={error} reload={refresh} />
      <Hygiene key={revision} />
      <PullRequestsCard />
    </div>
  );
}

function StatusBoard({ repos, error, reload }) {
  const { data: pulls } = usePullRequests();
  const [filter, setFilter] = useState("all");
  const rows = rowsOf(repos ?? []);
  const groups = filters.map(({ id, label, matches }) => ({
    id,
    label,
    rows: matches ? rows.filter(({ checkout }) => checkout && matches(checkout)) : rows,
  }));
  const shown = groups.find((group) => group.id === filter).rows;
  return (
    <Card>
      <CardHeader className="flex flex-wrap items-start justify-between gap-2">
        <CardTitle>
          <h1>Git</h1>
        </CardTitle>
        <BulkActions reload={reload} rows={rows} />
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {!repos ? (
          <p className={error ? "text-destructive" : "text-muted-foreground"}>{error ?? "Loading repos…"}</p>
        ) : (
          <>
            <div role="group" aria-label="Show" className="flex flex-wrap gap-2">
              {groups.map((f) => (
                <Button key={f.id} size="sm" variant={filter === f.id ? "default" : "outline"} aria-pressed={filter === f.id} onClick={() => setFilter(f.id)}>
                  {f.label} ({f.rows.length})
                </Button>
              ))}
            </div>
            {error && <p className="text-destructive">{error}</p>}
            {shown.length === 0 ? (
              <p className="text-muted-foreground">{rows.length === 0 ? "The workspace has no repos." : "Nothing matches this filter."}</p>
            ) : (
              <Table containerClassName="git-checkouts">
                <TableHeader>
                  <TableRow>
                    <TableHead>Repo</TableHead>
                    <TableHead>Branch</TableHead>
                    <TableHead>Changes</TableHead>
                    <TableHead>Ahead and behind</TableHead>
                    <TableHead>Stashes</TableHead>
                    <TableHead>Last commit</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {shown.map(({ key, ...row }) => (
                    <CheckoutRow key={key} {...row} pulls={pulls} />
                  ))}
                </TableBody>
              </Table>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}
