import { AlertTriangle } from "lucide-react";
import { api, type OverlayPreview as Preview } from "@/lib/api";
import { useAsync } from "@/lib/useAsync";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DialogFooter } from "@/components/ui/dialog";

interface PreviewProps {
  overlayId: string;
  onCancel: () => void;
  onActivate: () => void;
}

export function OverlayPreview({ overlayId, onCancel, onActivate }: PreviewProps) {
  const { data, error, loading } = useAsync(() => api.previewOverlay(overlayId), overlayId);
  return (
    <>
      {error ? (
        <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          {error}
        </p>
      ) : data ? (
        <PreviewDetails preview={data} />
      ) : (
        <p className="text-xs text-muted-foreground">Checking what activation would change…</p>
      )}
      <p className="text-xs text-muted-foreground">
        Your main checkouts are not changed. Services that don't use its repos keep running.
      </p>
      <DialogFooter>
        <Button variant="outline" onClick={onCancel}>Cancel</Button>
        <Button disabled={loading || !data || data.blocked} onClick={onActivate}>Activate</Button>
      </DialogFooter>
    </>
  );
}

function PreviewDetails({ preview: p }: { preview: Preview }) {
  return (
    <div className="flex flex-col gap-4 text-sm">
      {p.warnings.length > 0 && (
        <div role="alert" className="flex flex-col gap-1.5 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-xs">
          <p className="flex items-center gap-1.5 font-medium">
            <AlertTriangle aria-hidden="true" className="size-3.5" />
            {p.blocked ? "Cannot activate yet" : "Check before activating"}
          </p>
          <ul className="list-inside list-disc [overflow-wrap:anywhere]">
            {p.warnings.map((w) => (
              <li key={w}>{w}</li>
            ))}
          </ul>
        </div>
      )}

      <Section title="Repos">
        {p.repos.map((r) => (
          <div key={r.repo} className="flex flex-wrap items-center gap-2 text-xs">
            <span className="break-all font-mono font-medium">{r.repo}</span>
            <span className="break-all font-mono text-muted-foreground">{r.branch}</span>
            <Badge variant={r.exists ? "secondary" : "outline"}>{r.exists ? "existing worktree" : p.blocked ? "not created" : "will create worktree"}</Badge>
            {r.pre.length > 0 && <span className="text-muted-foreground">before: {r.pre.join(", ")}</span>}
            {r.post.length > 0 && <span className="text-muted-foreground">after: {r.post.join(", ")}</span>}
          </div>
        ))}
      </Section>

      <Section title="Services to rebuild and recreate" empty="No mapped services.">
        {p.rebuilt.map((name) => (
          <span key={name} className="font-mono text-xs">
            {name}
          </span>
        ))}
      </Section>

      {!p.composePending && p.repos.every((repo) => repo.exists) && <ComposeChanges preview={p} />}
    </div>
  );
}

function ComposeChanges({ preview: p }: { preview: Preview }) {
  return (
    <>
      <Section title="New containers, only in the branch" empty="None.">
        {p.added.map((svc) => (
          <div key={svc.name} className="flex flex-wrap items-center gap-2 text-xs">
            <span className="font-mono">{svc.name}</span>
            {svc.mapped ? (
              <span className="text-muted-foreground">runs from its mapped repo</span>
            ) : (
              <span className="text-amber-700 dark:text-amber-400">
                not mapped{svc.suggested.length > 0 ? `, suggested ${svc.suggested[0]}` : ""}
              </span>
            )}
          </div>
        ))}
      </Section>

      <Section title="Changed by the branch" empty="None.">
        {p.changed.map((name) => (
          <span key={name} className="font-mono text-xs">
            {name}
          </span>
        ))}
      </Section>

      <Section title="Removed by the branch" empty="None." note="Their containers are stopped and removed.">
        {p.removed.map((name) => (
          <span key={name} className="font-mono text-xs">
            {name}
          </span>
        ))}
      </Section>
    </>
  );
}

function Section({
  title,
  empty,
  note,
  children,
}: {
  title: string;
  empty?: string;
  note?: string;
  children?: React.ReactNode;
}) {
  const items = Array.isArray(children) ? children.filter(Boolean).length : children ? 1 : 0;
  return (
    <section className="flex flex-col gap-1.5">
      <h3 className="text-xs font-medium text-muted-foreground">{title}</h3>
      {items === 0 && empty ? <p className="text-xs text-muted-foreground">{empty}</p> : <div className="flex flex-col gap-1">{children}</div>}
      {note && items > 0 && <p className="text-xs text-muted-foreground">{note}</p>}
    </section>
  );
}
