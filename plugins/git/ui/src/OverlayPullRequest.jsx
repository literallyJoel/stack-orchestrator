import { useState } from "react";
import { call, can, host, openDialog, Select, useFeature } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Checkbox } from "/sdk/bandstand/checkbox.js";
import { Input } from "/sdk/bandstand/input.js";
import { Textarea } from "/sdk/bandstand/textarea.js";
import { refreshPullRequests } from "./hooks.js";
import "./style.css";

function PullRequestForm({ overlay }) {
  const [repo, setRepo] = useState(overlay.repos[0].repo);
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [draft, setDraft] = useState(false);
  const [pending, setPending] = useState(null);
  const [error, setError] = useState("");
  const [opened, setOpened] = useState(null);
  const assist = useFeature("agentAssist") && can("git.DraftPullRequest");
  const branch = overlay.repos.find((r) => r.repo === repo).branch;
  const open = async (e) => {
    e.preventDefault();
    if (pending || !title.trim()) return;
    setPending("open");
    setError("");
    try {
      setOpened(await call("git.OpenPullRequest", { repo, branch, title: title.trim(), body, draft }));
      refreshPullRequests();
    } catch (err) {
      setError(err.message);
    }
    setPending(null);
  };
  const draftWithAgent = async () => {
    setPending("draft");
    setError("");
    try {
      const written = await call("git.DraftPullRequest", repo, branch);
      setTitle(written.title);
      setBody(written.body);
    } catch (err) {
      setError(err.message);
    }
    setPending(null);
  };
  if (opened) {
    return (
      <div className="flex flex-col items-start gap-2">
        <p className="text-sm">Opened pull request #{opened.number}.</p>
        <Button variant="outline" onClick={() => void host.openURL(opened.url)}>
          View on GitHub
        </Button>
      </div>
    );
  }
  return (
    <form onSubmit={(e) => void open(e)}>
      <fieldset className="flex min-w-0 flex-col gap-3" disabled={pending !== null}>
        <label className="flex flex-col gap-1.5 text-sm font-medium">
          Branch
          <Select value={repo} onChange={setRepo}>
            {overlay.repos.map((r) => (
              <option key={r.repo} value={r.repo}>
                {r.repo}: {r.branch}
              </option>
            ))}
          </Select>
        </label>
        <label className="flex flex-col gap-1.5 text-sm font-medium">
          Title
          <Input value={title} onChange={(e) => setTitle(e.target.value)} />
        </label>
        <label className="flex flex-col gap-1.5 text-sm font-medium">
          Description
          <Textarea rows={8} value={body} onChange={(e) => setBody(e.target.value)} />
        </label>
        {assist && (
          <div className="flex flex-col items-start gap-1">
            <Button type="button" size="sm" variant="outline" onClick={() => void draftWithAgent()}>
              {pending === "draft" ? "An agent is writing…" : "Write with an agent"}
            </Button>
            <span className="text-xs text-muted-foreground">Replaces the title and description with what an agent writes from the branch's commits. Check them before opening.</span>
          </div>
        )}
        <label className="flex items-center gap-2 text-sm">
          <Checkbox checked={draft} onCheckedChange={setDraft} />
          Open as a draft
        </label>
        <p className="text-xs text-muted-foreground">Push the branch first. The pull request targets the repo's default branch.</p>
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
        <div className="flex justify-end">
          <Button type="submit" disabled={!title.trim()}>
            {pending === "open" ? "Opening…" : "Open pull request"}
          </Button>
        </div>
      </fieldset>
    </form>
  );
}

/** The overlay.actions placement: opens a pull request on GitHub for one of the overlay's branches. */
export default function OverlayPullRequest({ overlay }) {
  if (!can("git.OpenPullRequest") || overlay.repos.length === 0) return null;
  const open = () =>
    openDialog(() => <PullRequestForm overlay={overlay} />, {
      title: `Open a pull request from ${overlay.id}`,
      description: "Others will see it on GitHub.",
    });
  return (
    <Button size="sm" variant="outline" onClick={() => void open()}>
      Open pull request…
    </Button>
  );
}
