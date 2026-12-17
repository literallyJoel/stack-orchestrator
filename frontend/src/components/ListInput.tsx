import { useRef, useState } from "react";
import { X } from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * A list of short text values, such as user names or addresses, as removable
 * chips. Enter, a comma or leaving the field adds what was typed; pasting a
 * comma-separated list adds each value.
 */
export function ListInput({ id, value, onChange, onDraftChange, placeholder, className, ...aria }: {
  id?: string;
  value: string[];
  onChange: (value: string[]) => void;
  /** Hears the text typed but not yet added, so a form can count it as a change. */
  onDraftChange?: (draft: string) => void;
  placeholder?: string;
  className?: string;
  "aria-describedby"?: string;
}) {
  const [draft, setDraftState] = useState("");
  const setDraft = (text: string) => {
    setDraftState(text);
    onDraftChange?.(text.trim());
  };
  const input = useRef<HTMLInputElement>(null);
  const add = (text: string) => {
    const items = [...new Set(text.split(",").map((s) => s.trim()).filter((s) => s && !value.includes(s)))];
    if (items.length > 0) onChange([...value, ...items]);
    setDraft("");
  };

  return (
    <div
      className={cn(
        "flex min-h-7 w-full flex-wrap items-center gap-1 rounded-md border border-input bg-card px-1 py-0.5 text-sm transition-colors",
        "focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/30 md:text-xs/relaxed",
        className,
      )}
      onClick={(e) => { if (e.target === e.currentTarget) input.current?.focus(); }}
    >
      {value.map((item) => (
        <span key={item} className="inline-flex max-w-full items-center gap-0.5 rounded border border-border bg-muted py-px ps-1.5 pe-0.5 text-xs">
          <span className="truncate">{item}</span>
          <button
            type="button"
            className="grid size-4 shrink-0 place-items-center rounded-sm text-muted-foreground hover:bg-background hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
            aria-label={`Remove ${item}`}
            onClick={() => onChange(value.filter((v) => v !== item))}
          >
            <X size={11} aria-hidden="true" />
          </button>
        </span>
      ))}
      <input
        ref={input}
        id={id}
        {...aria}
        className="h-5 min-w-24 flex-1 bg-transparent px-1 outline-none placeholder:text-muted-foreground"
        value={draft}
        placeholder={value.length === 0 ? placeholder : "Add another"}
        onChange={(e) => (e.target.value.includes(",") ? add(e.target.value) : setDraft(e.target.value))}
        onKeyDown={(e) => {
          if (e.key === "Enter" && draft.trim()) {
            e.preventDefault();
            add(draft);
          } else if (e.key === "Backspace" && draft === "" && value.length > 0) {
            onChange(value.slice(0, -1));
          }
        }}
        onBlur={() => draft.trim() && add(draft)}
      />
    </div>
  );
}
