export function ErrorDetails({ message, error }: { message: string; error: string }) {
  return (
    <div className="grid min-w-0 grid-cols-1 gap-1 text-sm wrap-anywhere">
      <p role="alert" className="text-destructive">{message}</p>
      <details className="text-muted-foreground">
        <summary className="cursor-pointer font-medium">Technical details</summary>
        <p className="mt-1">{error}</p>
      </details>
    </div>
  );
}
