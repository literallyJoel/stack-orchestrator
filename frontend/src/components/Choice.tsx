import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

type Option<T extends string> = { value: T; label: string };

export function Choice<T extends string>({
  value,
  options,
  onChange,
  label,
  itemLabel,
}: {
  value: T;
  options: Option<T>[];
  onChange: (value: T) => void;
  label: string;
  itemLabel: (option: Option<T>) => string;
}) {
  return (
    <ToggleGroup value={[value]} onValueChange={(v) => v[0] && onChange(v[0] as T)} variant="outline" size="sm" aria-label={label}>
      {options.map((o) => (
        <ToggleGroupItem key={o.value} value={o.value} aria-label={itemLabel(o)}>
          {o.label}
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  );
}

export type View = "browse" | "table";

export function ViewChoice({ value, onChange, label }: { value: View; onChange: (value: View) => void; label: string }) {
  return (
    <Choice
      value={value}
      onChange={onChange}
      label={label}
      options={[
        { value: "browse", label: "Browse" },
        { value: "table", label: "Table" },
      ]}
      itemLabel={(o) => `${o.label} view`}
    />
  );
}

export const showLabel = (o: { label: string }) => `Show ${o.label.toLowerCase()}`;
