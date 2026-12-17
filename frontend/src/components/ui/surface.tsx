import { useRender } from "@base-ui/react/use-render"
import { cn } from "@/lib/utils"

// Exported for elements that can't render a Surface, such as a tabs list.
const surfaceClassName =
  "rounded-[0.7rem] border-[1.5px] border-outline bg-card text-card-foreground shadow-[3px_3px_var(--shadow)]"

function Surface({
  className,
  render,
  ...props
}: useRender.ComponentProps<"div">) {
  return useRender({
    props: { ...props, className: cn(surfaceClassName, className) },
    render,
    state: { slot: "surface" },
  })
}

export { Surface, surfaceClassName }
