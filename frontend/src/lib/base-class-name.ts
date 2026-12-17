import { cn } from "@/lib/utils"

// Base UI accepts either a string or a function of the component's current state.
export function baseClassName<State>(
  defaults: string | string[],
  className?: string | ((state: State) => string | undefined)
) {
  return typeof className === "function"
    ? (state: State) => cn(defaults, className(state))
    : cn(defaults, className)
}
