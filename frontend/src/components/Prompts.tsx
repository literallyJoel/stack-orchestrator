import { useEffect, useRef, useState } from "react";
import { kind, onEvent } from "@/lib/host";
import { promptApi, type Prompt } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";

/**
 * Asks the user the questions desktop parts ask with prompt.ask, such as the
 * ssh plugin's passphrases and host keys, one at a time, oldest first. Closing
 * the dialog cancels the question.
 */
export function Prompts() {
  const [pending, setPending] = useState<Prompt[]>([]);
  useEffect(() => {
    if (kind !== "desktop") return;
    // A change that arrives first is newer than the list asked for.
    let changed = false;
    const stop = onEvent("prompts:changed", (event) => {
      changed = true;
      setPending(event.data ?? []);
    });
    promptApi.pending().then((list) => { if (!changed) setPending(list); }, () => {});
    return stop;
  }, []);
  const prompt = pending[0];
  return (
    <Dialog open={!!prompt} onOpenChange={(open) => { if (!open && prompt) void promptApi.cancel(prompt.id).catch(() => {}); }}>
      {prompt && (
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{prompt.title}</DialogTitle>
            {prompt.plugin && <DialogDescription>Asked by {prompt.plugin}</DialogDescription>}
          </DialogHeader>
          <PromptForm key={prompt.id} prompt={prompt} />
        </DialogContent>
      )}
    </Dialog>
  );
}

function PromptForm({ prompt }: { prompt: Prompt }) {
  const input = useRef<HTMLInputElement>(null);
  const [error, setError] = useState<string>();
  const [submitted, setSubmitted] = useState(false);
  const confirm = prompt.kind === "confirm" || prompt.kind === "hostKey";
  const reply = async (request: () => Promise<void>) => {
    setError(undefined);
    setSubmitted(true);
    if (input.current) input.current.value = "";
    try {
      await request();
    } catch (failure) {
      setError(errorMessage(failure));
      setSubmitted(false);
    }
  };
  return (
    <form className="grid gap-3" onSubmit={(event) => {
      event.preventDefault();
      const answer = confirm ? "yes" : input.current?.value ?? "";
      void reply(() => promptApi.answer(prompt.id, answer));
    }}>
      {prompt.message && (
        <p className="max-h-44 overflow-auto whitespace-pre-wrap break-words rounded-md bg-muted p-3 font-mono text-xs">{prompt.message}</p>
      )}
      {prompt.kind === "hostKey" && <p className="text-sm text-muted-foreground">Verify the fingerprint with your server before trusting this key.</p>}
      {!confirm && (
        <Input ref={input} aria-label={prompt.title} type={prompt.kind === "secret" ? "password" : "text"}
          autoComplete="off" autoFocus disabled={submitted} />
      )}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" disabled={submitted}>{prompt.kind === "hostKey" ? "Trust host" : confirm ? "Approve" : "Continue"}</Button>
        <Button type="button" variant="outline" onClick={() => void reply(() => promptApi.cancel(prompt.id))}>Cancel</Button>
      </div>
    </form>
  );
}
