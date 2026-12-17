import { useState } from "react";
import { call } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Checkbox } from "/sdk/bandstand/checkbox.js";
import { PullRequestBadge, PullRequestGroups, usePullRequestGroups } from "./PullRequests.jsx";
import "./style.css";

const same = (a, b) => a.repo === b.repo && a.number === b.number;
const findPull = (open, pick) => open.find((r) => r.repo === pick.repo)?.pullRequests.find((pr) => pr.number === pick.number);

// A matching branch usually belongs to one feature across repos. A fork
// can use the same branch name for an unrelated change.
function toggle(picked, open, pick) {
  if (picked.some((p) => same(p, pick))) return picked.filter((p) => !same(p, pick));
  const pr = findPull(open, pick);
  const next = [...picked.filter((p) => p.repo !== pick.repo), pick];
  if (pr.fork) return next;
  for (const r of open) {
    const match = r.pullRequests.find((p) => !p.fork && p.branch === pr.branch);
    if (match && !next.some((p) => p.repo === r.repo)) next.push({ repo: r.repo, number: match.number });
  }
  return next;
}

export default function PullRequestSource({ onPick }) {
  const result = usePullRequestGroups();
  const { open } = result;
  const [picked, setPicked] = useState([]);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const unavailable = picked.filter((p) => !findPull(open, p));
  const canFetch = !busy && picked.length > 0 && unavailable.length === 0;
  const submit = async (e) => {
    e.preventDefault();
    if (!canFetch) return;
    setBusy(true);
    setFailure("");
    try {
      onPick(await call("git.FetchPullRequests", picked));
    } catch (err) {
      setFailure(err.message);
      setBusy(false);
    }
  };
  return (
    <form className="flex flex-col gap-3" onSubmit={submit}>
      <PullRequestGroups result={result}>
        {(r) => r.pullRequests.map((pr) => {
          const pick = { repo: r.repo, number: pr.number };
          return (
            <label key={pr.number} className="flex items-start gap-2 py-0.5 text-sm">
              <Checkbox
                className="mt-0.5"
                disabled={busy}
                checked={picked.some((p) => same(p, pick))}
                onCheckedChange={() => {
                  setFailure("");
                  setPicked((now) => toggle(now, open, pick));
                }}
              />
              <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
                {pr.title}
                <span className="font-mono text-xs text-muted-foreground">{pr.fork ? `${pr.branch} (fork)` : pr.branch}</span>
                <PullRequestBadge pr={pr} />
              </span>
            </label>
          );
        })}
      </PullRequestGroups>
      {open.some((r) => r.pullRequests.some((pr) => pr.fork)) && (
        <p className="text-xs text-muted-foreground">Forks use pr/&lt;number&gt; for review. You can't push changes back to the fork.</p>
      )}
      {unavailable.length > 0 && !result.error && (
        <div className="flex flex-col items-start gap-2">
          <p role="alert" className="text-sm wrap-anywhere text-destructive">
            No longer available
            <span className="block font-medium">{unavailable.map((p) => `${p.repo} #${p.number}`).join(", ")}</span>
          </p>
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => {
            setPicked(picked.filter((p) => !unavailable.includes(p)));
            setFailure("");
          }}>
            Remove unavailable
          </Button>
        </div>
      )}
      {failure && <p role="alert" className="text-sm text-destructive">{failure}</p>}
      {open.length > 0 && (
        <div className="flex justify-end">
          <Button type="submit" disabled={!canFetch}>
            {busy ? "Fetching…" : "Use these branches"}
          </Button>
        </div>
      )}
    </form>
  );
}
