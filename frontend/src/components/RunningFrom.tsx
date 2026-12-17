import { can } from "@/lib/host";
import { ArrowUpRight, FolderGit2, GitBranch, Layers } from "lucide-react";
import { api, type Stack, type StackCheckout } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { useAsync } from "@/lib/useAsync";
import { Badge } from "@/components/ui/badge";
import { DeactivateButton } from "./DeactivateButton";
import { ParkDialog, parkable } from "./ParkDialog";

/** Shows what the stack runs from, and the branch each of its repos is on. */
export function RunningFrom({ stack, activeOverlayId }: { stack: Stack; activeOverlayId?: string }) {
  const { refreshKey, openOverlay } = useActions();
  const checkouts = useAsync(() => api.stackCheckouts(stack.id), `${refreshKey}:${activeOverlayId ?? ""}`);
  return (
    <section className="stack-run" data-overlay={activeOverlayId ? true : undefined} aria-labelledby="stack-run-heading">
      <div className="stack-run-header">
        <span className="stack-overlay-icon" aria-hidden="true">
          {activeOverlayId ? <Layers size={17} /> : <FolderGit2 size={17} />}
        </span>
        <div className="min-w-0 flex-1">
          <p className="section-label" id="stack-run-heading">Running from</p>
          {activeOverlayId ? (
            <button type="button" className="stack-overlay-link" onClick={() => openOverlay(activeOverlayId)}>
              {activeOverlayId}<ArrowUpRight size={14} aria-hidden="true" />
            </button>
          ) : <p className="stack-run-name">Main checkouts</p>}
        </div>
        <div className="flex flex-wrap gap-2">
          {activeOverlayId ? <DeactivateButton /> : can("OverlayService.Park") && parkable(checkouts.data ?? []).length > 0 && <ParkDialog checkouts={parkable(checkouts.data ?? [])} />}
        </div>
      </div>
      {checkouts.error ? (
        <p role="alert" className="text-sm text-destructive">{checkouts.error}</p>
      ) : checkouts.data && checkouts.data.length === 0 ? (
        <p className="text-sm text-muted-foreground">Map the stack's services to repos in Settings to see the branches they run from.</p>
      ) : (
        <ul className="stack-checkouts" aria-label="Checkouts">
          {(checkouts.data ?? []).map((checkout) => <CheckoutRow key={checkout.repo} checkout={checkout} />)}
        </ul>
      )}
    </section>
  );
}

function CheckoutRow({ checkout }: { checkout: StackCheckout }) {
  const { repo, branch, overlay, changed, ahead, behind, error } = checkout;
  return (
    <li className="stack-checkout" data-overlay={overlay ? true : undefined}>
      <span className="font-semibold [overflow-wrap:anywhere]">{repo}</span>
      {error ? <span className="text-xs text-destructive [overflow-wrap:anywhere]">{error}</span> : (
        <>
          <span className="stack-checkout-branch" title={checkout.path}>
            <GitBranch size={13} aria-hidden="true" />{branch || "detached HEAD"}
          </span>
          <span className="flex flex-wrap gap-1">
            {overlay && <Badge variant="outline">{overlay}</Badge>}
            {checkout.onDefault && !overlay && <Badge variant="outline" className="text-muted-foreground">default</Badge>}
            {changed > 0 && <Badge variant="secondary">{changed} changed</Badge>}
            {ahead > 0 && <Badge variant="outline" title="Commits not on upstream">↑{ahead}</Badge>}
            {behind > 0 && <Badge variant="outline" title="Upstream commits the branch does not have">↓{behind}</Badge>}
          </span>
        </>
      )}
    </li>
  );
}
