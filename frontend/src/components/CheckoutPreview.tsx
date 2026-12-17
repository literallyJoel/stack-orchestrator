import { useId, type ReactElement } from "react";
import { Tooltip } from "@base-ui/react/tooltip";
import type { RepoUpdate } from "@/lib/api";
import { cn } from "@/lib/utils";
import { surfaceClassName } from "@/components/ui/surface";

export function CheckoutPreview({ trigger, updates }: { trigger: ReactElement; updates: RepoUpdate[] }) {
  const id = useId();
  if (updates.length === 0) return trigger;
  const shown = updates.slice(0, 3);

  return (
    <Tooltip.Root>
      <Tooltip.Trigger render={trigger} delay={250} aria-describedby={id} />
      <Tooltip.Portal>
        <Tooltip.Positioner sideOffset={6} align="start" className="z-50">
          <Tooltip.Popup
            id={id}
            role="tooltip"
            className={cn(surfaceClassName, "grid max-h-[var(--available-height)] w-80 max-w-[var(--available-width)] gap-2 overflow-y-auto px-3 py-2 text-xs")}
          >
            {shown.map(({ repo, ahead, aheadSubjects, behind, subjects, changed, modified, untracked }) => (
              <div key={repo} className="grid min-w-0 gap-1.5 [overflow-wrap:anywhere]">
                <p className="font-bold">{repo}</p>
                {!!ahead && <PreviewSection label="Ahead of upstream" count={ahead} unit="commit" values={aheadSubjects} />}
                {behind > 0 && <PreviewSection label="Behind upstream" count={behind} unit="commit" values={subjects} />}
                {!!changed && (
                  <PreviewSection label="Local changes" count={changed} unit="file"
                    values={[...(modified ?? []), ...(untracked ?? []).map((file) => `${file} (untracked)`)].slice(0, 8)} />
                )}
              </div>
            ))}
            {updates.length > shown.length && (
              <p className="text-muted-foreground">+{updates.length - shown.length} more {updates.length - shown.length === 1 ? "repo" : "repos"}</p>
            )}
          </Tooltip.Popup>
        </Tooltip.Positioner>
      </Tooltip.Portal>
    </Tooltip.Root>
  );
}

function PreviewSection({ label, count, unit, values = [] }: {
  label: string;
  count: number;
  unit: string;
  values?: string[];
}) {
  return (
    <div>
      <p className="font-semibold">{label} <span className="font-normal text-muted-foreground">· {count} {unit}{count === 1 ? "" : "s"}</span></p>
      {values.length > 0 && (
        <ul className="list-disc space-y-0.5 pl-4">
          {values.map((value, index) => <li className="line-clamp-2" key={index}>{value}</li>)}
        </ul>
      )}
      {values.length > 0 && count > values.length && (
        <p className="text-muted-foreground">+{count - values.length} more</p>
      )}
    </div>
  );
}
