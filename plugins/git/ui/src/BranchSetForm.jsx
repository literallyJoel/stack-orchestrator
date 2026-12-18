import { useState } from "react";
import { call, Select } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Checkbox } from "/sdk/bandstand/checkbox.js";
import { Input } from "/sdk/bandstand/input.js";
import { Label } from "/sdk/bandstand/label.js";
import "./style.css";

/**
 * Creates one branch in the repos picked, and calls onDone with the set and
 * what git.CreateBranchSet started. With offerStart, it also asks whether to
 * start an overlay or a temporary overlay of the new branches.
 */
export function BranchSetForm({ repos, offerStart = false, onDone }) {
  const [branch, setBranch] = useState("");
  const [base, setBase] = useState("");
  const [picked, setPicked] = useState([]);
  const [start, setStart] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submit = async (e) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    const set = { branch: branch.trim(), repos: picked, base: base.trim(), start };
    try {
      onDone({ set, started: await call("git.CreateBranchSet", set) });
    } catch (err) {
      setError(err.message);
      setBusy(false);
    }
  };
  return (
    <form className="flex flex-col gap-3" onSubmit={(e) => void submit(e)}>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="git-branch-set-branch">Branch</Label>
        <Input id="git-branch-set-branch" autoFocus value={branch} placeholder="feat/login" onChange={(e) => setBranch(e.target.value)} />
      </div>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1 text-sm font-medium">Repos</legend>
        {repos.map((repo) => (
          <label key={repo} className="flex items-center gap-2 font-mono text-xs">
            <Checkbox
              checked={picked.includes(repo)}
              onCheckedChange={(checked) => setPicked((now) => (checked ? [...now, repo] : now.filter((r) => r !== repo)))}
            />
            {repo}
          </label>
        ))}
      </fieldset>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="git-branch-set-base">Start from</Label>
        <Input id="git-branch-set-base" value={base} placeholder="Each repo's default branch" onChange={(e) => setBase(e.target.value)} />
      </div>
      {offerStart && (
        <label className="flex flex-col gap-1.5 text-sm font-medium">
          Then
          <Select value={start} onChange={setStart}>
            <option value="">Only create the branches</option>
            <option value="overlay">Start an overlay on them</option>
            <option value="temporary">Start a temporary overlay on them</option>
          </Select>
        </label>
      )}
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <div className="flex justify-end">
        <Button type="submit" disabled={busy || !branch.trim() || picked.length === 0}>
          {busy ? "Creating…" : "Create branches"}
        </Button>
      </div>
    </form>
  );
}

/** The repos a branch set can use: those the overview could read. */
export const repoNames = (overview) => overview.filter((r) => !r.error).map((r) => r.name);
