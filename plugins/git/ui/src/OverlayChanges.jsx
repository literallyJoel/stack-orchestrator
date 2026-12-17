import { can, host, openDialog } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";
import { plural } from "@stack-orchestrator/plugin-ui/format.js";
import "./style.css";

/** One repo's commits and changed files, from a RepoChanges of the plugin's methods. */
export function RepoChanges({ repo, branch, comparison: c, compareUrl, error }) {
  return (
    <section aria-label={repo} className="flex flex-col gap-2 rounded-md border p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-medium">
          {repo} <span className="font-mono text-xs text-muted-foreground">{branch}</span>
        </h3>
        {compareUrl && (
          <Button size="sm" variant="link" onClick={() => void host.openURL(compareUrl)}>
            Compare on GitHub
          </Button>
        )}
      </div>
      {error ? (
        <p className="text-sm text-destructive">{error}</p>
      ) : (
        <>
          <p className="text-sm text-muted-foreground">
            {plural(c.totalCommits, "commit")}, {plural(c.files.length, "file")} changed, +{c.insertions} −{c.deletions}, against{" "}
            <span className="font-mono text-xs">{c.base}</span>
          </p>
          {c.commits.length > 0 && (
            <ol aria-label="Commits" className="flex flex-col gap-0.5 text-sm">
              {c.commits.map((commit) => (
                <li key={commit.hash} className="truncate">
                  <code className="font-mono text-xs text-muted-foreground">{commit.hash.slice(0, 7)}</code> {commit.subject}
                </li>
              ))}
              {c.totalCommits > c.commits.length && <li className="text-muted-foreground">and {c.totalCommits - c.commits.length} more</li>}
            </ol>
          )}
          {c.files.length > 0 && (
            <ul aria-label="Files" className="flex flex-col gap-0.5 font-mono text-xs">
              {c.files.map((file) => (
                <li key={file.path} className="flex justify-between gap-3">
                  <span className="min-w-0 break-all">{file.oldPath ? `${file.oldPath} → ${file.path}` : file.path}</span>
                  <span className="shrink-0 text-muted-foreground">{file.binary ? "binary" : `+${file.insertions} −${file.deletions}`}</span>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  );
}

function Changes({ overlay }) {
  const { data, error } = useCall("git.Changes", overlay);
  if (!data) return <p className={error ? "text-sm text-destructive" : "text-sm text-muted-foreground"}>{error ?? "Loading…"}</p>;
  return (
    <div className="flex flex-col gap-3">
      {data.map((changes) => (
        <RepoChanges key={changes.repo} {...changes} />
      ))}
    </div>
  );
}

/** The overlay.actions placement: what each of the overlay's branches changes against its repo's default branch. */
export default function OverlayChanges({ overlay }) {
  if (!can("git.Changes")) return null;
  const open = () =>
    openDialog(() => <Changes overlay={overlay.id} />, {
      title: `What ${overlay.id} changes`,
      description: "Each branch's commits and changed files against its repo's default branch.",
    });
  return (
    <Button size="sm" variant="outline" onClick={() => void open()}>
      Changes
    </Button>
  );
}
