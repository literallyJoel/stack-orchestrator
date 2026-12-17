import * as React from "react"
import { Toggle as TogglePrimitive } from "@base-ui/react/toggle"
import { ToggleGroup as ToggleGroupPrimitive } from "@base-ui/react/toggle-group"
import { cva, type VariantProps } from "class-variance-authority"
import { baseClassName } from "@/lib/base-class-name"

const toggleVariants = cva(
  [
    "group/toggle inline-flex items-center justify-center gap-1 rounded-md text-xs font-medium whitespace-nowrap",
    "transition-all outline-none hover:bg-muted hover:text-foreground focus-visible:border-ring focus-visible:ring-[3px]",
    "focus-visible:ring-ring/50 disabled:pointer-events-none disabled:opacity-50 aria-invalid:border-destructive",
    "aria-invalid:ring-destructive/20 data-pressed:bg-secondary data-pressed:text-secondary-foreground dark:aria-invalid:ring-destructive/40",
    "[&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
  ],
  {
    variants: {
      variant: {
        default: "bg-transparent",
        outline: "border border-input bg-transparent",
      },
      size: {
        default:
          "h-7 min-w-7 px-2 has-data-[icon=inline-end]:pr-1.5 has-data-[icon=inline-start]:pl-1.5",
        sm: "h-6 min-w-6 rounded-[min(var(--radius-md),8px)] px-2 text-[0.625rem] has-data-[icon=inline-end]:pr-1.5 has-data-[icon=inline-start]:pl-1.5 [&_svg:not([class*='size-'])]:size-3",
        lg: "h-8 min-w-8 px-2.5 has-data-[icon=inline-end]:pr-2 has-data-[icon=inline-start]:pl-2",
      },
    },
  }
)

type ToggleOptions = VariantProps<typeof toggleVariants> & { spacing?: number }

const ToggleGroupContext = React.createContext<ToggleOptions>({})

function ToggleGroup<Value extends string>({
  className,
  variant,
  size,
  spacing = 2,
  style,
  children,
  ...props
}: ToggleGroupPrimitive.Props<Value> & ToggleOptions) {
  return (
    <ToggleGroupPrimitive
      data-slot="toggle-group"
      data-variant={variant}
      data-size={size}
      data-spacing={spacing}
      style={(state) => ({
        "--gap": spacing,
        ...(typeof style === "function" ? style(state) : style),
      })}
      className={baseClassName(
        "group/toggle-group flex w-fit items-center gap-[--spacing(var(--gap))] rounded-md data-[size=sm]:rounded-[min(var(--radius-md),8px)] data-vertical:flex-col data-vertical:items-stretch",
        className
      )}
      {...props}
    >
      <ToggleGroupContext.Provider value={{ variant, size, spacing }}>
        {children}
      </ToggleGroupContext.Provider>
    </ToggleGroupPrimitive>
  )
}

function ToggleGroupItem({
  className,
  variant: itemVariant,
  size: itemSize,
  ...props
}: TogglePrimitive.Props & VariantProps<typeof toggleVariants>) {
  const {
    variant = itemVariant ?? "default",
    size = itemSize ?? "default",
    spacing,
  } = React.useContext(ToggleGroupContext)

  return (
    <TogglePrimitive
      data-slot="toggle-group-item"
      data-variant={variant}
      data-size={size}
      data-spacing={spacing}
      className={baseClassName(
        [
          toggleVariants({ variant, size }),
          "shrink-0 focus:z-10 data-[spacing=0]:rounded-none data-[spacing=0]:px-2",
          "group-data-horizontal/toggle-group:data-[spacing=0]:first:rounded-l-md group-data-horizontal/toggle-group:data-[spacing=0]:last:rounded-r-md group-data-horizontal/toggle-group:data-[spacing=0]:not-first:border-l-0",
          "group-data-vertical/toggle-group:data-[spacing=0]:first:rounded-t-md group-data-vertical/toggle-group:data-[spacing=0]:last:rounded-b-md group-data-vertical/toggle-group:data-[spacing=0]:not-first:border-t-0",
        ],
        className
      )}
      {...props}
    />
  )
}

export { ToggleGroup, ToggleGroupItem }
