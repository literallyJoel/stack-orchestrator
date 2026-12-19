import type { ComponentProps } from "react";

export function Select({
  value,
  onChange,
  children,
  ...props
}: Pick<ComponentProps<"select">, "id" | "title" | "aria-describedby" | "children" | "disabled"> & {
  value: string;
  onChange: (value: string) => void;
}) {
  return (
    // WebKit can include the selected option's full width in a dialog's scroll area.
    <span className="grid min-w-0 max-w-full grid-cols-1 overflow-hidden rounded-md focus-within:ring-2 focus-within:ring-ring/50">
      <select
        {...props}
        className="h-9 w-full min-w-0 truncate rounded-md border bg-background px-3 text-sm -outline-offset-2"
        value={value}
        onChange={(e) => onChange(e.target.value)}
      >
        {children}
      </select>
    </span>
  );
}
