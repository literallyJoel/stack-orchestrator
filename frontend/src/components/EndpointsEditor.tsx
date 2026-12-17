import type { Endpoint } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

/** How many endpoints a stack may list: the server refuses more. */
export const maxEndpoints = 24;

/** An endpoint as it is typed: every field is text until it is saved. */
export type EndpointRow = { key: number; url: string; name: string; status: string };

let nextKey = 0;

export const blankRow = (): EndpointRow => ({ key: nextKey++, url: "", name: "", status: "" });

export function rowsOf(endpoints: Endpoint[] | null | undefined): EndpointRow[] {
  return (endpoints ?? []).map((e) => ({ key: nextKey++, url: e.url, name: e.name ?? "", status: e.expectedStatus ? String(e.expectedStatus) : "" }));
}

const isBlank = (row: EndpointRow) => row.url.trim() === "" && row.name.trim() === "" && row.status.trim() === "";

type EndpointProblem = { field: "url" | "status"; message: string };

function problemWith(row: EndpointRow): EndpointProblem | null {
  if (isBlank(row)) return null;
  const url = row.url.trim();
  let parsed: URL | undefined;
  try {
    parsed = new URL(url);
  } catch {
    // Reported below.
  }
  // Browsers repair missing or extra slashes in HTTP URLs. The server receives the original text.
  if (!parsed?.hostname || !/^https?:\/\/[^/\\]/i.test(url)) {
    return { field: "url", message: "Enter a full URL that starts with http:// or https://." };
  }
  if (parsed.username || parsed.password) return { field: "url", message: "The URL can't hold a user name or password." };
  if (url.includes("#")) return { field: "url", message: "The URL can't have a fragment (a # part)." };
  const status = row.status.trim();
  if (status !== "" && !(/^\d{3}$/.test(status) && Number(status) >= 100 && Number(status) <= 599)) {
    return { field: "status", message: "The expected status must be a code from 100 to 599." };
  }
  return null;
}

/** The rows as the stack's endpoints; unused rows are left out. */
export function endpointsOf(rows: EndpointRow[]): Endpoint[] {
  return rows.filter((row) => !isBlank(row)).map((row) => ({
    url: row.url.trim(),
    ...(row.name.trim() ? { name: row.name.trim() } : {}),
    ...(row.status.trim() ? { expectedStatus: Number(row.status) } : {}),
  }));
}

/** Whether the rows can be saved: each is fine, and there are no more than the server allows. */
export const rowsAreValid = (rows: EndpointRow[]) =>
  !rows.some(problemWith) && endpointsOf(rows).length <= maxEndpoints;

type Props = {
  rows: EndpointRow[];
  only: boolean;
  onChange: (rows: EndpointRow[]) => void;
  onOnlyChange: (only: boolean) => void;
};

/**
 * The HTTP endpoints the dashboard probes besides the ones it finds in the
 * Compose files. It stays read-only elsewhere: this only edits the stack's settings.
 */
export function EndpointsEditor({ rows, only, onChange, onOnlyChange }: Props) {
  const edit = (key: number, change: Partial<EndpointRow>) => onChange(rows.map((row) => (row.key === key ? { ...row, ...change } : row)));
  const used = endpointsOf(rows).length;
  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-1 text-sm font-medium">Endpoints</legend>
      <p className="text-xs text-muted-foreground">
        The dashboard checks these every 30 seconds while the stack runs, besides the endpoints it finds in the
        Compose files (published ports and Traefik labels). Give a URL it already finds to set its name or expected status.
        Without an expected status, any answer below 500 counts as up.
      </p>
      {rows.length > 0 && (
        <ul className="flex flex-col gap-3">
          {rows.map((row, index) => {
            const problem = problemWith(row);
            const errorId = `endpoint-${row.key}-error`;
            const invalid = { "aria-invalid": true, "aria-describedby": errorId };
            const n = index + 1;
            return (
              <li key={row.key} className="flex flex-col gap-1.5">
                <div className="grid items-center gap-2 sm:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_5.5rem_auto]">
                  <Input value={row.url} placeholder="https://example.com/health" aria-label={`URL of endpoint ${n}`}
                    {...(problem?.field === "url" && invalid)} className="font-mono text-xs"
                    onChange={(e) => edit(row.key, { url: e.target.value })} />
                  <Input value={row.name} placeholder="Name (optional)" aria-label={`Name of endpoint ${n}`}
                    onChange={(e) => edit(row.key, { name: e.target.value })} />
                  <Input value={row.status} placeholder="Status" inputMode="numeric" aria-label={`Expected status of endpoint ${n}`}
                    {...(problem?.field === "status" && invalid)}
                    onChange={(e) => edit(row.key, { status: e.target.value })} />
                  <Button type="button" variant="ghost" size="sm" aria-label={`Remove endpoint ${n}`}
                    onClick={() => onChange(rows.filter((r) => r.key !== row.key))}>
                    Remove
                  </Button>
                </div>
                {problem && <p id={errorId} role="alert" className="text-xs text-destructive">{problem.message}</p>}
              </li>
            );
          })}
        </ul>
      )}
      {used > maxEndpoints && (
        <p role="alert" className="text-xs text-destructive">A stack can list at most {maxEndpoints} endpoints.</p>
      )}
      <div>
        <Button type="button" variant="outline" size="sm" disabled={rows.length >= maxEndpoints}
          onClick={() => onChange([...rows, blankRow()])}>
          Add endpoint
        </Button>
      </div>
      <div className="flex items-center gap-2">
        <Checkbox id="endpoints-only" checked={only} onCheckedChange={(checked) => onOnlyChange(checked)} />
        <Label htmlFor="endpoints-only">Check only these endpoints</Label>
      </div>
    </fieldset>
  );
}
