import type * as React from "react"
import { Badge } from "@/components/ui/badge"
import { cn } from "@/lib/utils"

// Without a tone this is a plain outline badge. Each tone sets the fill. The
// first three also set the text colour; the others tint a band colour into the
// card colour and keep the badge's text.
const tones = {
  positive: "text-positive [--fill:var(--positive-fill)]",
  warning: "text-ink [--fill:var(--sun)]",
  destructive:
    "text-destructive [--fill:color-mix(in_srgb,var(--destructive)_13%,var(--card))]",
  sun: "[--fill:color-mix(in_srgb,var(--sun)_33%,var(--card))]",
  pink: "[--fill:color-mix(in_srgb,var(--pink)_33%,var(--card))]",
  teal: "[--fill:color-mix(in_srgb,var(--teal)_33%,var(--card))]",
  neutral: "[--fill:color-mix(in_srgb,var(--border)_33%,var(--card))]",
}

type StatusTone = keyof typeof tones

function StatusBadge({
  tone,
  className,
  ...props
}: Omit<React.ComponentProps<typeof Badge>, "variant"> & {
  tone?: StatusTone
}) {
  return (
    <Badge
      data-slot="status-badge"
      variant="outline"
      // The outline variant's own fill has a dark-mode form, so this needs one too.
      className={cn(
        tone && ["bg-(--fill) dark:bg-(--fill)", tones[tone]],
        className
      )}
      {...props}
    />
  )
}

export { StatusBadge, type StatusTone }
