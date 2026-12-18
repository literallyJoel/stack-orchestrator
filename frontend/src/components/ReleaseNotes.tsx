import { useState, type ReactNode } from "react";
import { PreviewCard } from "@base-ui/react/preview-card";
import { ExternalLink } from "lucide-react";
import { appUpdateApi, serverApi } from "@/lib/api";
import { kind, openURL } from "@/lib/host";
import { parseNotes, type UpdateRange } from "@/lib/releaseNotes";
import { useAsync } from "@/lib/useAsync";
import { cn } from "@/lib/utils";
import { surfaceClassName } from "@/components/ui/surface";

export function ReleaseLink({ url, children }: { url: string; children: ReactNode }) {
  return (
    <a href={url} className="inline-flex items-center gap-1 underline underline-offset-3 hover:text-foreground"
      onClick={(e) => { e.preventDefault(); void openURL(url); }}>
      {children}
      <ExternalLink size={12} aria-hidden="true" />
    </a>
  );
}

/** The preview mounts its notes only when opened. A portal keeps it clear of clipped cards and the rail. */
export function ReleasePreview({ range, children }: { range: UpdateRange; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <PreviewCard.Root open={open} onOpenChange={setOpen}>
      <PreviewCard.Trigger render={<button type="button" />} delay={250} closeDelay={150}
        aria-expanded={open} onClick={() => setOpen(true)}
        className="text-start underline decoration-dotted underline-offset-3 hover:text-foreground focus-visible:outline-offset-[-1px]">
        {children}
      </PreviewCard.Trigger>
      <PreviewCard.Portal>
        <PreviewCard.Positioner align="start" sideOffset={6} collisionPadding={10} className="z-50">
          <PreviewCard.Popup className={cn(surfaceClassName, "w-88 max-w-(--available-width) max-h-[min(24rem,var(--available-height))] overflow-y-auto overscroll-contain p-3")}>
            <ReleaseNotes range={range} preview />
          </PreviewCard.Popup>
        </PreviewCard.Positioner>
      </PreviewCard.Portal>
    </PreviewCard.Root>
  );
}

/** All the changes since the installed version, including releases skipped on the way. */
export function ReleaseNotes({ range, preview = false }: { range: UpdateRange; preview?: boolean }) {
  const { plugin = "", from, to, url } = range;
  const source = kind === "web" ? serverApi : appUpdateApi;
  const notes = useAsync(() => source.notes(plugin, from, to), `${plugin}:${from}:${to}`);
  const releases = notes.loading ? [] : (notes.data ?? [])
    .map((note) => ({ ...note, groups: parseNotes(note.body) }))
    .filter((note) => note.groups.length > 0);

  return (
    <section aria-label="What’s new" className="grid min-w-0 gap-2 text-xs [overflow-wrap:anywhere]">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        {releases.length > 0 && <h3 className="text-sm font-bold">What’s new</h3>}
        <ReleaseLink url={url}>Release notes</ReleaseLink>
      </div>
      {notes.loading && <p className="text-muted-foreground">Loading changes…</p>}
      {releases.length > 0 && (
        <div className={cn("grid gap-3", !preview && "max-h-[min(32vh,20rem)] overflow-y-auto overscroll-contain rounded-lg border bg-muted/30 p-3")}>
          {releases.map((note) => (
            <article key={note.version} className="grid min-w-0 gap-2 border-b pb-3 last:border-0 last:pb-0">
              <header className="flex flex-wrap items-baseline gap-2 font-bold">
                <ReleaseLink url={note.url}>v{note.version}</ReleaseLink>
                {note.date && <time className="text-muted-foreground font-normal" dateTime={note.date}>{note.date}</time>}
              </header>
              {note.groups.map(({ label, entries }, i) => (
                <div key={i} className="grid gap-1">
                  {label && <h4 className={cn("font-bold", label === "Breaking changes" && "text-destructive")}>{label}</h4>}
                  <ul className={cn("grid gap-1 leading-relaxed", label && "list-disc ps-4")}>
                    {entries.map(({ scope, subject, pr }, j) => (
                      <li key={j} className="whitespace-pre-line">
                        {scope && <strong>{scope}: </strong>}{subject}
                        {pr && <> <ReleaseLink url={pr.url}>#{pr.number}</ReleaseLink></>}
                      </li>
                    ))}
                  </ul>
                </div>
              ))}
            </article>
          ))}
        </div>
      )}
    </section>
  );
}
