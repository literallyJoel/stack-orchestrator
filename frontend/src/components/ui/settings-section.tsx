"use client"

import * as React from "react"
import type { LucideIcon } from "lucide-react"
import { Surface } from "@/components/ui/surface"
import { cn } from "@/lib/utils"

// A Tailwind class can't be built from a prop, so each accent is spelled out.
const accents = {
  purple: "[--section-accent:var(--purple)]",
  sun: "[--section-accent:var(--sun)]",
  pink: "[--section-accent:var(--pink)]",
  teal: "[--section-accent:var(--teal)]",
  orange: "[--section-accent:var(--orange)]",
}

function SettingsSection({
  title,
  description,
  icon: Icon,
  accent,
  action,
  className,
  children,
  ...props
}: Omit<React.ComponentProps<"section">, "title"> & {
  title: string
  description?: string
  icon: LucideIcon
  accent: keyof typeof accents
  action?: React.ReactNode
}) {
  const headingId = React.useId()
  return (
    <Surface
      render={<section {...props} />}
      data-slot="settings-section"
      aria-labelledby={headingId}
      className={cn(
        "min-w-0 overflow-clip border-t-[0.28rem] border-t-(color:--section-accent)",
        accents[accent],
        className
      )}
    >
      <header className="flex flex-wrap items-center gap-x-[0.8rem] gap-y-[0.65rem] border-b border-outline bg-[color-mix(in_srgb,var(--section-accent)_19%,var(--card))] px-4 py-[0.85rem] max-[680px]:px-3">
        <span className="grid size-[2.2rem] flex-none place-items-center rounded-[0.45rem] border border-outline bg-(--section-accent) text-primary-foreground">
          <Icon size={19} aria-hidden="true" />
        </span>
        <div className="min-w-0 flex-[1_1_12rem]">
          <h2
            id={headingId}
            className="font-sans text-[clamp(1.55rem,3vw,2.15rem)] leading-[1.1] font-bold tracking-[-0.055em] [overflow-wrap:anywhere]"
          >
            {title}
          </h2>
          {description && <p className="text-sm text-muted-foreground">{description}</p>}
        </div>
        {action != null && <div>{action}</div>}
      </header>
      <div className="min-w-0 p-[clamp(0.75rem,2vw,1rem)] [overflow-wrap:anywhere]">
        {children}
      </div>
    </Surface>
  )
}

export { SettingsSection }
