import { useState } from "react";
import { toast } from "sonner";
import { AlertTriangle, Copy, Share2 } from "lucide-react";
import { api, type Overlay } from "@/lib/api";
import { useAsync } from "@/lib/useAsync";
import { copyText } from "@/lib/host";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";

export function ShareOverlayDialog({ overlay }: { overlay: Overlay }) {
  const [open, setOpen] = useState(false);
  const [includeSteps, setIncludeSteps] = useState(false);
  const hasSteps = overlay.repos.some((repo) => (repo.pre?.length ?? 0) + (repo.post?.length ?? 0) > 0);
  const hasEnv = Object.keys(overlay.env ?? {}).length > 0;
  const key = open ? `${overlay.id}:${includeSteps}` : "";
  const share = useAsync(async () => {
    if (open) return { key, value: await api.shareOverlay(overlay.id, includeSteps) };
  }, key);
  // useAsync keeps the previous result while the new selection loads.
  const current = share.data?.key === key ? share.data.value : undefined;
  const text = current?.text ?? "";
  const noOrigin = current?.noOrigin ?? [];

  const copy = async () => {
    try {
      await copyText(text);
      toast.success("Overlay copied", { description: "Paste it into a chat. They import it from Overlays." });
    } catch {
      toast.error("Could not copy the overlay");
    }
  };

  return (
    <Dialog open={open} onOpenChange={(next) => {
      setOpen(next);
      if (next) setIncludeSteps(false);
    }}>
      <DialogTrigger render={<Button variant="outline" size="sm" />}>
        <Share2 aria-hidden="true" />Share…
      </DialogTrigger>
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Share {overlay.id}</DialogTitle>
          <DialogDescription>
            Paste this into a chat. Whoever gets it chooses <strong>Import…</strong> in Overlays, and each repo is found in
            their workspace by its origin, whatever they named the folder.
          </DialogDescription>
        </DialogHeader>
        {hasSteps && (
          <div className="flex items-start gap-3">
            <Switch id="share-steps" checked={includeSteps} onCheckedChange={setIncludeSteps} />
            <Label htmlFor="share-steps" className="flex flex-col items-start gap-0.5">
              <span>Include steps</span>
              <span className="text-xs font-normal text-muted-foreground">
                Steps run commands. Whoever imports the overlay sees them and chooses whether to keep them. Check them for
                credentials or personal paths first.
              </span>
            </Label>
          </div>
        )}
        {share.error ? (
          <p role="alert" className="text-sm text-destructive [overflow-wrap:anywhere]">{share.error}</p>
        ) : (
          <Textarea
            aria-label="Overlay to share"
            readOnly
            value={text}
            placeholder="Preparing…"
            spellCheck={false}
            rows={10}
            className="overlay-step-run max-h-72"
            onFocus={(event) => event.currentTarget.select()}
          />
        )}
        {noOrigin.length > 0 && (
          <p className="flex items-start gap-1.5 text-xs text-amber-700 dark:text-amber-400">
            <AlertTriangle aria-hidden="true" className="mt-px size-3.5 shrink-0" />
            {noOrigin.length === 1
              ? `${noOrigin[0]} has no origin remote, so it can only be matched by its folder name.`
              : `${noOrigin.join(", ")} have no origin remote, so they can only be matched by their folder names.`}
          </p>
        )}
        <p className="text-xs text-muted-foreground">
          Only the overlay's name, repos and branches{includeSteps ? " and steps" : ""} are shared.
          {hasEnv && " Its environment variables stay here."}
        </p>
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>Close</Button>
          <Button disabled={!text || share.loading} onClick={() => void copy()}>
            <Copy aria-hidden="true" />Copy
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
