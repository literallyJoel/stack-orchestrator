import { useEffect, useState } from "react";
import { ChevronLeft, ChevronRight, ShieldQuestion, TriangleAlert } from "lucide-react";
import { approvalApi, type Approval } from "@/lib/api";
import { onEvent } from "@/lib/host";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";

function ordered(requests: Iterable<Approval>) {
  return [...requests].sort((a, b) => Date.parse(a.asked) - Date.parse(b.asked));
}

function usePendingApprovals() {
  const [requests, setRequests] = useState<Approval[]>([]);
  const [error, setError] = useState("");
  const [version, setVersion] = useState(0);

  useEffect(() => {
    let live = true;
    // A request may arrive or close elsewhere while the snapshot is in flight.
    let changes: Map<string, Approval | undefined> | undefined = new Map();
    const requested = onEvent("approval.requested", ({ data }) => {
      changes?.set(data.id, data);
      setRequests((list) => ordered([...list.filter((r) => r.id !== data.id), data]));
    });
    const answered = onEvent("approval.closed", ({ data }) => {
      changes?.set(data.id, undefined);
      setRequests((list) => list.filter((r) => r.id !== data.id));
    });
    approvalApi.pending().then((list) => {
      if (!live) return;
      const pending = new Map(list.map((request) => [request.id, request]));
      changes?.forEach((request, id) => {
        if (request) pending.set(id, request);
        else pending.delete(id);
      });
      setRequests(ordered(pending.values()));
      setError("");
    }, (e: unknown) => {
      if (live) setError(errorMessage(e));
    }).finally(() => { changes = undefined; });
    return () => {
      live = false;
      requested();
      answered();
    };
  }, [version]);

  return { requests, error, refresh: () => setVersion((v) => v + 1) };
}

export function ApprovalRequests() {
  const { requests, error, refresh } = usePendingApprovals();
  // Pin the review to one ID. A new request or a decision on another device
  // must never put a different action under the user's pointer.
  const [selected, select] = useState<string>();
  const index = requests.findIndex((r) => r.id === selected);
  const current = requests[index];
  const [saving, setSaving] = useState(false);
  const [failure, setFailure] = useState<{ id: string; message: string }>();
  if (!error && !requests.length) return null;

  async function decide(approve: boolean) {
    setSaving(true);
    setFailure(undefined);
    try {
      await approvalApi.decide(current.id, approve);
      select((id) => id === current.id ? undefined : id);
    } catch (e) {
      setFailure({ id: current.id, message: errorMessage(e) });
      refresh();
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="pointer-events-none sticky top-2 z-30 mb-3 flex flex-wrap justify-center gap-2" role="status">
      {error && (
        <Button variant="outline" className="pointer-events-auto" title={error} onClick={refresh}>
          <TriangleAlert /> Retry loading requests
        </Button>
      )}
      {requests.length > 0 && (
        <Dialog open={!!current} onOpenChange={(open) => select(open ? requests[0].id : undefined)}>
          <DialogTrigger render={<Button size="lg" className="pointer-events-auto" />}>
            <ShieldQuestion /> Review {requests.length} {requests.length === 1 ? "request" : "requests"}
          </DialogTrigger>
          {current && (
            <DialogContent className="max-h-[calc(100dvh-2rem)] grid-rows-[auto_minmax(0,1fr)_auto] gap-3 overflow-auto sm:max-w-lg">
              <DialogHeader>
                <DialogTitle>Review request</DialogTitle>
                <DialogDescription>
                  {current.badge === "interrupting" ? "This action can interrupt your work." : "This action needs your permission."}
                </DialogDescription>
              </DialogHeader>
              <div key={current.id} tabIndex={0} className="min-h-16 overflow-auto rounded-md border bg-muted/50 p-3">
                <div className="font-medium">{current.client || "An agent"} wants to run</div>
                <div className="mt-1 font-mono text-sm font-semibold">{current.tool}</div>
                {current.summary && (
                  <pre className="mt-2 border-t pt-2 font-mono text-xs leading-relaxed whitespace-pre-wrap">{current.summary}</pre>
                )}
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {failure?.id === current.id && (
                  <p role="alert" className="max-h-20 w-full overflow-auto text-destructive">Could not record the answer. {failure.message}</p>
                )}
                {requests.length > 1 && (
                  <div className="flex items-center gap-1 tabular-nums">
                    <Button aria-label="Previous request" size="icon-lg" variant="outline" disabled={index === 0}
                      onClick={() => select(requests[index - 1].id)}><ChevronLeft /></Button>
                    <span aria-live="polite">{index + 1} of {requests.length}</span>
                    <Button aria-label="Next request" size="icon-lg" variant="outline" disabled={index === requests.length - 1}
                      onClick={() => select(requests[index + 1].id)}><ChevronRight /></Button>
                  </div>
                )}
                <div className="ml-auto flex gap-2">
                  <Button size="lg" variant="outline" disabled={saving} onClick={() => void decide(false)}>Deny</Button>
                  <Button size="lg" disabled={saving} onClick={() => void decide(true)}>Approve</Button>
                </div>
              </div>
            </DialogContent>
          )}
        </Dialog>
      )}
    </div>
  );
}
