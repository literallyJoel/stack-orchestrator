export function InlineStatus({ text, busy = false }: { text: string; busy?: boolean }) {
  return (
    <span role="status" className="flex items-center gap-2 text-xs text-muted-foreground">
      {busy && <span aria-hidden="true" className="size-3 animate-spin rounded-full border-2 border-current border-t-transparent" />}
      {text}
    </span>
  );
}
