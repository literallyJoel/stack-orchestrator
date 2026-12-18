import { useEffect, useEffectEvent, useRef, useState } from "react";
import { AlertTriangle, CircleCheck, CircleDashed, Download, GitBranch } from "lucide-react";
import { api, type ImportRepo, type OverlayImport, type OverlayStep } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { useInlineJob } from "@/lib/inlineJob";
import { errorMessage } from "@/lib/format";
import { can } from "@/lib/host";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";

const branchSources: Record<string, string> = {
  local: "Branch is here",
  origin: "On origin, updated when added",
  "": "Fetched when added",
};

export function ImportOverlayDialog() {
  const { watchJob } = useActions();
  const launch = useInlineJob();
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const [preview, setPreview] = useState<OverlayImport | null>(null);
  const [checking, setChecking] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [acceptSteps, setAcceptSteps] = useState(false);

  // The steps someone accepts must belong to the exact text they reviewed.
  const reviewId = useRef(0);
  const resetReview = () => {
    reviewId.current++;
    setChecking(false);
    setPreview(null);
    setProblem(null);
    setAcceptSteps(false);
    launch.reset();
  };

  const review = async (keepName = false) => {
    const id = ++reviewId.current;
    setChecking(true);
    setProblem(null);
    try {
      const next = await api.previewOverlayImport(text);
      if (id !== reviewId.current) return;
      setPreview(next);
      if (!keepName) setName(next.freeName);
    } catch (e) {
      if (id === reviewId.current) setProblem(errorMessage(e));
    } finally {
      if (id === reviewId.current) setChecking(false);
    }
  };

  const add = async (activate: boolean) => {
    const id = name.trim();
    const job = await launch.run(() => api.importOverlay(text, id, acceptSteps, activate));
    if (!job) return;
    watchJob(job.id, activate
      ? { title: `Import ${id}`, description: "The stack now runs from it" }
      : { title: `Import ${id}`, description: `${id} is in Overlays` });
    setOpen(false);
  };

  const missing = preview?.repos.filter((repo) => !repo.repo) ?? [];
  const withSteps = preview?.repos.filter((repo) => (repo.pre?.length ?? 0) + (repo.post?.length ?? 0) > 0) ?? [];
  const canAdd = preview !== null && missing.length === 0 && name.trim() !== "" && !launch.running;
  const canApply = canAdd && !preview.repos.some((repo) => repo.applyProblem);

  return (
    <Dialog open={open} onOpenChange={(next) => {
      if (launch.running) return;
      setOpen(next);
      if (next) {
        setText("");
        resetReview();
      }
    }}>
      <DialogTrigger render={<Button variant="outline" />}>
        <Download aria-hidden="true" />Import…
      </DialogTrigger>
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{preview ? `Import ${preview.name}` : "Import an overlay"}</DialogTitle>
          <DialogDescription>
            {preview
              ? "Nothing changes until you add it."
              : "Paste what someone copied with Share. Each repo is matched to one in your workspace by its origin."}
          </DialogDescription>
        </DialogHeader>

        {!preview ? (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="import-text">Shared overlay</Label>
            <Textarea
              id="import-text"
              value={text}
              rows={10}
              spellCheck={false}
              className="overlay-step-run max-h-72"
              placeholder={'{\n  "stackOrchestratorOverlay": 1,\n  …\n}'}
              onChange={(event) => {
                if (checking || problem) resetReview();
                setText(event.target.value);
              }}
            />
          </div>
        ) : (
          <div className="flex flex-col gap-4">
            <NameField preview={preview} name={name} onChange={setName} />
            <section className="grid gap-2" aria-label="Repos">
              <h3 className="section-label">Repos</h3>
              <ul className="grid gap-2">
                {preview.repos.map((repo) => (
                  <li key={repo.origin || repo.sharedAs}>
                    <RepoMatch repo={repo} onCloned={() => void review(true)} />
                  </li>
                ))}
              </ul>
            </section>
            {withSteps.length > 0 && <SharedSteps repos={withSteps} accepted={acceptSteps} onAcceptedChange={setAcceptSteps} />}
          </div>
        )}

        {(problem ?? launch.error) && (
          <p role="alert" className="text-sm text-destructive [overflow-wrap:anywhere]">{problem ?? launch.error}</p>
        )}
        {missing.length > 0 && (
          <p className="text-xs text-muted-foreground">
            Clone the {missing.length === 1 ? "repo" : `${missing.length} repos`} your workspace doesn't have to add this overlay.
          </p>
        )}
        <DialogFooter>
          {preview ? (
            <>
              <Button variant="outline" className="sm:mr-auto" disabled={launch.running} onClick={resetReview}>Back</Button>
              <Button variant="outline" disabled={!canAdd} onClick={() => void add(false)}>Add</Button>
              {can("OverlayService.Activate") && (
                <Button disabled={!canApply} onClick={() => void add(true)}>Add and apply</Button>
              )}
            </>
          ) : (
            <>
              <Button variant="outline" onClick={() => setOpen(false)}>Cancel</Button>
              <Button disabled={!text.trim() || checking} onClick={() => void review()}>{checking ? "Checking…" : "Review"}</Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function NameField({ preview, name, onChange }: { preview: OverlayImport; name: string; onChange: (name: string) => void }) {
  const taken = preview.freeName !== preview.name;
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor="import-name">Name</Label>
      <Input id="import-name" value={name} onChange={(event) => onChange(event.target.value)} />
      {preview.same ? (
        <p className="text-xs text-muted-foreground">
          You already have <strong>{preview.name}</strong> on these branches. Adding it again makes a second copy.
        </p>
      ) : taken && (
        <p className="text-xs text-muted-foreground">
          <strong>{preview.name}</strong> is taken here, so this one is named {preview.freeName}. You can change it.
        </p>
      )}
    </div>
  );
}

function matchText(repo: ImportRepo) {
  if (repo.matchedBy === "name") return `Matched to ${repo.repo} by folder name, with no origin to compare`;
  return repo.repo === repo.sharedAs ? "Matched by origin" : `Matched by origin to your ${repo.repo} folder`;
}

function RepoMatch({ repo, onCloned }: { repo: ImportRepo; onCloned: () => void }) {
  const found = repo.repo !== "";
  return (
    <div className="overlay-worktree" data-missing={found ? undefined : true}>
      <div className="flex min-w-0 flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="text-sm font-semibold [overflow-wrap:anywhere]">{repo.repo || repo.cloneFolder || repo.sharedAs}</p>
          {repo.origin && <p className="font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">{repo.origin}</p>}
          <p className="mt-0.5 flex items-start gap-1.5 font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">
            <GitBranch size={14} className="shrink-0" aria-hidden="true" />{repo.branch}
          </p>
        </div>
        {repo.applyProblem ? <Badge variant="outline">Cannot apply yet</Badge> : found
          ? <Badge variant={repo.branchSource === "local" ? "secondary" : "outline"}>{branchSources[repo.branchSource ?? ""]}</Badge>
          : <Badge variant="destructive">Not in your workspace</Badge>}
      </div>
      {found ? (
        <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <CircleCheck size={14} className="shrink-0 text-[var(--positive)]" aria-hidden="true" />{matchText(repo)}
        </p>
      ) : <CloneRepo repo={repo} onCloned={onCloned} />}
      {repo.applyProblem && (
        <p className="flex items-start gap-1.5 text-xs">
          <AlertTriangle size={14} className="mt-px shrink-0" aria-hidden="true" />
          <span className="min-w-0 [overflow-wrap:anywhere]">{repo.applyProblem}</span>
        </p>
      )}
    </div>
  );
}

function CloneRepo({ repo, onCloned }: { repo: ImportRepo; onCloned: () => void }) {
  const clone = useInlineJob();
  const { succeeded } = clone;
  const cloned = useEffectEvent(onCloned);
  useEffect(() => {
    if (succeeded) cloned();
  }, [succeeded]);

  if (repo.cloneProblem) {
    return <p className="text-xs text-destructive [overflow-wrap:anywhere]">{repo.cloneProblem}</p>;
  }
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <p className="flex items-start gap-1.5 text-xs text-muted-foreground">
        <CircleDashed size={14} className="mt-px shrink-0" aria-hidden="true" />
        <span>
          You can reach it. Cloning puts it in a <span className="font-mono">{repo.cloneFolder}</span> folder.
          {!repo.remoteHasBranch && ` Its origin has no ${repo.branch} branch yet.`}
        </span>
      </p>
      {can("WorkspaceService.Clone") ? (
        <Button size="sm" disabled={clone.running} onClick={() => void clone.run(() => api.cloneRepo(repo.origin))}>
          {clone.running ? "Cloning…" : "Clone"}
        </Button>
      ) : <span className="text-xs text-muted-foreground">Ask an admin to clone it.</span>}
      {clone.error && <p role="alert" className="w-full text-xs text-destructive [overflow-wrap:anywhere]">{clone.error}</p>}
    </div>
  );
}

function SharedSteps({ repos, accepted, onAcceptedChange }: { repos: ImportRepo[]; accepted: boolean; onAcceptedChange: (on: boolean) => void }) {
  return (
    <section className="import-steps" aria-label="Shared steps">
      <h3 className="flex items-center gap-1.5 text-sm font-semibold">
        <AlertTriangle aria-hidden="true" className="size-4" />Steps from whoever shared it
      </h3>
      <p className="text-xs text-muted-foreground">
        These commands run in your worktrees each time the overlay is activated. Read them before you keep them.
      </p>
      {repos.map((repo) => (
        <div key={repo.origin || repo.sharedAs} className="grid gap-1.5">
          <p className="text-xs font-semibold">{repo.repo || repo.sharedAs}</p>
          <StepList label="Before activating" steps={repo.pre ?? []} />
          <StepList label="After activating" steps={repo.post ?? []} />
        </div>
      ))}
      <label className="flex cursor-pointer items-start gap-2">
        <Checkbox className="mt-0.5" checked={accepted} onCheckedChange={onAcceptedChange} />
        <span className="grid gap-0.5">
          <span className="text-sm font-bold">Keep these steps</span>
          <span className="text-xs text-muted-foreground">
            {accepted ? "They run when you activate the overlay." : "The overlay is added without them. You can add steps later in Edit."}
          </span>
        </span>
      </label>
    </section>
  );
}

function StepList({ label, steps }: { label: string; steps: OverlayStep[] }) {
  if (steps.length === 0) return null;
  return (
    <div className="grid gap-1">
      <p className="text-xs text-muted-foreground">{label}</p>
      <ol className="grid gap-1">
        {steps.map((step, index) => (
          <li key={index} className="overlay-step">
            {step.name && <span className="text-xs font-medium">{step.name}</span>}
            <pre className="overflow-x-auto font-mono text-xs whitespace-pre-wrap [overflow-wrap:anywhere]">{step.run}</pre>
          </li>
        ))}
      </ol>
    </div>
  );
}
