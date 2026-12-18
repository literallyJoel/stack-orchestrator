import type * as React from "react"
import { cn } from "@/lib/utils"

// The four-colour stripe along the top edge of its nearest positioned ancestor.
function BandStripe({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      aria-hidden="true"
      data-slot="band-stripe"
      className={cn(
        "bands-top pointer-events-none absolute inset-x-0 top-0 h-[0.35rem]",
        className
      )}
      {...props}
    />
  )
}

export { BandStripe }
