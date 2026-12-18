export const TONE = {
  green: "border-emerald-500/40 bg-emerald-500/15 text-emerald-700 dark:text-emerald-400",
  amber: "border-amber-500/40 bg-amber-500/15 text-amber-700 dark:text-amber-400",
  red: "border-destructive/40 bg-destructive/15 text-destructive",
  blue: "border-sky-500/40 bg-sky-500/15 text-sky-700 dark:text-sky-400",
  neutral: "border-border bg-muted text-muted-foreground",
};

export function Step({ n, title, hint }) {
  return (
    <div className="flex flex-col gap-0.5">
      <span className="flex items-center gap-2 text-sm font-medium">
        <span className="flex size-5 items-center justify-center rounded-full border text-xs">{n}</span>
        {title}
      </span>
      {hint && <span className="pl-7 text-xs text-muted-foreground">{hint}</span>}
    </div>
  );
}
