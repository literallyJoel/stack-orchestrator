import { useEffect, useRef, useState } from "react";
import { api, type Overlay, type OverlayRepo, type OverlayStep } from "@/lib/api";
import { useAsync } from "@/lib/useAsync";
import { useActions } from "@/lib/actions";
import { useInlineJob } from "@/lib/inlineJob";
import { can } from "@/lib/host";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { ArrowDown, ArrowUp, ChevronRight, Plus, Trash2, X } from "lucide-react";
import { BranchPicker } from "./BranchPicker";
import { OverlaySources } from "./OverlaySources";

/** What a new overlay's editor starts with, such as the branch picked in the compact temporary dialog. */
export type OverlayPrefill = { name?: string; repos: OverlayRepo[]; temporary?: boolean };

type Props = {
  /** The button that opens the editor. Left out when `open` is controlled. */
  trigger?: string;
  title: string;
  overlay?: Overlay;
  onSaved: (id: string) => void;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  prefill?: OverlayPrefill;
};

export function OverlayDialog({ trigger, title, overlay, onSaved, open: controlledOpen, onOpenChange, prefill }: Props) {
  const { perform, watchJob } = useActions();
  const launch = useInlineJob();
  const [ownOpen, setOwnOpen] = useState(false);
  const open = controlledOpen ?? ownOpen;
  const setOpen = (next: boolean) => {
    setOwnOpen(next);
    onOpenChange?.(next);
  };
  const [name, setName] = useState(overlay?.id ?? "");
  const [temporary, setTemporary] = useState(false);
  const [repos, setRepos] = useState(() => new Map<string, OverlayRepo>());
  const [env, setEnv] = useState<EnvRow[]>([]);
  const [repoQuery, setRepoQuery] = useState("");
  const editableRepos = !overlay?.active;
  const names = useAsync(() => (open && editableRepos ? api.repoNames() : Promise.resolve([])), `${open}/${editableRepos}`);

  const reset = () => {
    setName(overlay?.id ?? prefill?.name ?? "");
    setRepoQuery("");
    setTemporary(!overlay && Boolean(prefill?.temporary));
    setRepos(new Map((overlay?.repos ?? prefill?.repos ?? []).map((r) => [r.repo, r])));
    setEnv(Object.entries(overlay?.env ?? {}).map(([key, value]) => ({ key, value })));
    launch.reset();
  };
  // Opening starts from the overlay or prefill, whether the trigger or the parent opened it.
  const wasOpen = useRef(false);
  useEffect(() => {
    if (open && !wasOpen.current) reset();
    wasOpen.current = open;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
  const canStartTemporary = !overlay && can("OverlayService.StartTemporary");

  const update = (repo: string, patch: Partial<OverlayRepo>) =>
    setRepos((prev) => {
      const entry = prev.get(repo);
      return entry ? new Map(prev).set(repo, { ...entry, ...patch }) : prev;
    });

  const toggle = (repo: string, on: boolean) =>
    setRepos((prev) => {
      const next = new Map(prev);
      if (on) next.set(repo, { repo, branch: "" });
      else next.delete(repo);
      return next;
    });

  const picked = [...repos.values()];
  const variables = parseEnv(env);
  const envProblem = typeof variables === "string" ? variables : null;
  const canSave =
    (overlay || temporary ? true : name.trim() !== "") &&
    !launch.running &&
    picked.length > 0 &&
    picked.every((r) => r.branch !== "") &&
    envProblem === null;

  const save = async () => {
    if (typeof variables === "string") return;
    if (temporary) {
      // The same start as the compact dialog's: the name may stay empty.
      const job = await launch.run(() => api.startTemporaryOverlay(name.trim(), picked.map(trimScripts), variables));
      if (!job) return;
      watchJob(job.id, { title: "Temporary overlay", description: "The stack now runs from it. End it when you are done" });
      setOpen(false);
      return;
    }
    const saved = api.saveOverlay(overlay?.id ?? "", name.trim(), picked.map(trimScripts), variables);
    await perform(saved.then((id) => {
      setOpen(false);
      onSaved(id);
    }));
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (launch.running) return;
        setOpen(next);
      }}
    >
      {trigger && (
        <DialogTrigger render={<Button variant={overlay ? "outline" : "default"} size={overlay ? "sm" : "default"} />}>
          {!overlay && <Plus aria-hidden="true" />}
          {trigger}
        </DialogTrigger>
      )}
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <div className="flex flex-col gap-4">
          {!overlay && (
            <OverlaySources onPick={(source) => {
              if (source.name && !name.trim()) setName(source.name);
              setRepos(new Map(source.repos.map((r) => [r.repo, r])));
            }} />
          )}
          {!overlay && (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="overlay-name">Name</Label>
              <Input
                id="overlay-name"
                value={name}
                placeholder={temporary ? "Optional. Defaults to temp- and the first branch" : "For example, new-checkout"}
                onChange={(e) => setName(e.target.value)}
              />
            </div>
          )}
          {canStartTemporary && (
            <div className="flex items-center gap-3">
              <Switch id="overlay-temporary" checked={temporary} onCheckedChange={setTemporary} />
              <Label htmlFor="overlay-temporary" className="flex flex-col items-start gap-0.5">
                <span>Temporary: removed when you switch away</span>
                <span className="text-xs font-normal text-muted-foreground">
                  Runs the stack from it right away. Ending it, or switching to another run, removes its worktrees and the overlay.
                </span>
              </Label>
            </div>
          )}
          <fieldset className="flex min-w-0 flex-col gap-4">
            <legend className="mb-1 text-sm font-medium">Repos and branches</legend>
            {names.error && <p className="text-sm text-destructive">{names.error}</p>}
            {editableRepos ? (
              <Input
                aria-label="Search repos"
                type="search"
                className="h-8 text-xs"
                placeholder="Search repos"
                value={repoQuery}
                onChange={(e) => setRepoQuery(e.target.value)}
              />
            ) : (
              <p className="text-xs text-muted-foreground">
                Use Switch branch to change a running checkout. Deactivate the overlay to add or remove repos.
              </p>
            )}
            {overlay?.worktrees.some((wt) => wt.exists && !repos.has(wt.repo)) && (
              <p className="text-xs text-muted-foreground">Worktrees for deselected repos stay on disk. You can manage them in Repos.</p>
            )}
            {(editableRepos ? names.data ?? [] : [...repos.keys()])
              .filter((repo) => repos.has(repo) || repo.toLowerCase().includes(repoQuery.trim().toLowerCase()))
              .map((repo) => {
              const current = repos.get(repo);
              return (
                <div key={repo} className="grid grid-cols-1 items-start gap-2 sm:grid-cols-[14rem_minmax(0,1fr)] sm:gap-3">
                  <div className="flex min-w-0 items-center gap-2 pt-2">
                    <Checkbox id={`repo-${repo}`} checked={Boolean(current)} disabled={!editableRepos} onCheckedChange={(checked) => toggle(repo, checked)} />
                    <Label htmlFor={`repo-${repo}`} className="break-all font-mono text-xs">
                      {repo}
                    </Label>
                  </div>
                  {current ? (
                    <div className="flex min-w-0 flex-col gap-2">
                      {editableRepos ? (
                        <BranchPicker repo={repo} value={current.branch} onChange={(branch) => update(repo, { branch })} />
                      ) : (
                        <span className="break-all pt-2 font-mono text-xs">{current.branch}</span>
                      )}
                      <Scripts repo={repo} current={current} onChange={(patch) => update(repo, patch)} />
                    </div>
                  ) : (
                    <span className="hidden pt-2 text-xs text-muted-foreground sm:block">Not included</span>
                  )}
                </div>
              );
            })}
          </fieldset>
          <EnvEditor rows={env} repos={picked.map((r) => r.repo)} onChange={setEnv} problem={envProblem} />
        </div>
        {launch.error && <p role="alert" className="text-sm text-destructive [overflow-wrap:anywhere]">{launch.error}</p>}
        <DialogFooter>
          <Button variant="outline" disabled={launch.running} onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button onClick={save} disabled={!canSave}>
            {temporary ? (launch.running ? "Starting…" : "Start temporary overlay") : overlay ? "Save overlay" : "Create overlay"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function Scripts({ repo, current, onChange }: { repo: string; current: OverlayRepo; onChange: (patch: Partial<OverlayRepo>) => void }) {
  const before = current.pre?.length ?? 0;
  const after = current.post?.length ?? 0;
  const [open, setOpen] = useState(before + after > 0);
  const summary = before + after === 0 ? "None" : [before && `${before} before`, after && `${after} after`].filter(Boolean).join(" · ");
  return (
    <Collapsible open={open} onOpenChange={setOpen} className="overlay-steps">
      <CollapsibleTrigger className="overlay-steps-trigger">
        <ChevronRight aria-hidden="true" className="overlay-steps-chevron" size={14} />
        <span className="font-medium">Steps</span>
        <span className="text-muted-foreground">{summary}</span>
      </CollapsibleTrigger>
      <CollapsibleContent className="flex flex-col gap-4 pt-2">
        <p className="text-xs text-muted-foreground">
          Steps run with <code>sh</code> in the {repo} worktree, with the overlay's environment, and stop at the first command that fails. A step that is just a file in the repo, such as <code>scripts/setup.sh</code>, runs that script. Use a script for anything long or shared.
        </p>
        <StepList
          label="Before activating"
          hint="After the worktree is ready, before services are recreated."
          idPrefix={`pre-${repo}`}
          steps={current.pre ?? []}
          onChange={(pre) => onChange({ pre })}
        />
        <StepList
          label="After activating"
          hint="Once the recreated services are running."
          idPrefix={`post-${repo}`}
          steps={current.post ?? []}
          onChange={(post) => onChange({ post })}
        />
      </CollapsibleContent>
    </Collapsible>
  );
}

function StepList({
  label,
  hint,
  idPrefix,
  steps,
  onChange,
}: {
  label: string;
  hint: string;
  idPrefix: string;
  steps: OverlayStep[];
  onChange: (steps: OverlayStep[]) => void;
}) {
  const edit = (index: number, patch: Partial<OverlayStep>) =>
    onChange(steps.map((step, i) => (i === index ? { ...step, ...patch } : step)));
  const move = (index: number, by: number) => {
    const next = [...steps];
    const [step] = next.splice(index, 1);
    next.splice(index + by, 0, step);
    onChange(next);
  };
  return (
    <fieldset className="flex min-w-0 flex-col gap-2">
      <legend className="text-xs font-semibold">{label}</legend>
      <p className="-mt-1 text-xs text-muted-foreground">{hint}</p>
      {steps.length > 0 && (
        <ol className="flex min-w-0 flex-col gap-2">
          {steps.map((step, index) => (
            <li key={index} className="overlay-step">
              <div className="flex min-w-0 items-center gap-1.5">
                <span className="overlay-step-number" aria-hidden="true">{index + 1}</span>
                <Input
                  id={`${idPrefix}-name-${index}`}
                  aria-label={`${label} step ${index + 1} name`}
                  className="h-7 min-w-0 flex-1 text-xs"
                  value={step.name}
                  placeholder="Name, such as Install dependencies"
                  onChange={(e) => edit(index, { name: e.target.value })}
                />
                <Button type="button" variant="ghost" size="icon-sm" disabled={index === 0}
                  aria-label={`Move ${label.toLowerCase()} step ${index + 1} up`} onClick={() => move(index, -1)}>
                  <ArrowUp aria-hidden="true" />
                </Button>
                <Button type="button" variant="ghost" size="icon-sm" disabled={index === steps.length - 1}
                  aria-label={`Move ${label.toLowerCase()} step ${index + 1} down`} onClick={() => move(index, 1)}>
                  <ArrowDown aria-hidden="true" />
                </Button>
                <Button type="button" variant="ghost" size="icon-sm"
                  aria-label={`Remove ${label.toLowerCase()} step ${index + 1}`} onClick={() => onChange(steps.filter((_, i) => i !== index))}>
                  <Trash2 aria-hidden="true" />
                </Button>
              </div>
              <Textarea
                id={`${idPrefix}-run-${index}`}
                aria-label={`${label} step ${index + 1} command`}
                className="overlay-step-run"
                value={step.run}
                rows={1}
                spellCheck={false}
                autoCapitalize="off"
                autoCorrect="off"
                placeholder={"vpr build\nor scripts/setup.sh"}
                onChange={(e) => edit(index, { run: e.target.value })}
              />
            </li>
          ))}
        </ol>
      )}
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="w-fit"
        onClick={() => onChange([...steps, { name: "", run: "" }])}
      >
        <Plus aria-hidden="true" />
        Add step
      </Button>
    </fieldset>
  );
}

function trimSteps(steps: OverlayStep[] | undefined): OverlayStep[] | undefined {
  const kept = (steps ?? [])
    .map((step) => ({ name: step.name.trim(), run: step.run.trim() }))
    .filter((step) => step.run !== "");
  return kept.length > 0 ? kept : undefined;
}

function trimScripts(r: OverlayRepo): OverlayRepo {
  return { repo: r.repo, branch: r.branch, pre: trimSteps(r.pre), post: trimSteps(r.post) };
}

type EnvRow = { key: string; value: string };

function parseEnv(rows: EnvRow[]): Record<string, string> | string {
  const variables = new Map<string, string>();
  for (const row of rows) {
    const key = row.key.trim();
    if (!key) {
      if (row.value.trim()) return "Give every variable a name.";
      continue;
    }
    if (variables.has(key)) return `${key} is set more than once.`;
    variables.set(key, row.value);
  }
  return Object.fromEntries(variables);
}

function EnvEditor({
  rows,
  repos,
  onChange,
  problem,
}: {
  rows: EnvRow[];
  repos: string[];
  onChange: (rows: EnvRow[]) => void;
  problem: string | null;
}) {
  const edit = (index: number, patch: Partial<EnvRow>) =>
    onChange(rows.map((row, i) => (i === index ? { ...row, ...patch } : row)));
  const insert = (index: number, token: string) => edit(index, { value: rows[index].value + token });
  return (
    <fieldset className="flex min-w-0 flex-col gap-2">
      <legend className="mb-1 text-sm font-medium">Environment</legend>
      <p className="text-xs text-muted-foreground">
        Set for this overlay's steps and the services it recreates. Canonical services never see them. Use the buttons for paths in the overlay.
      </p>
      {rows.map((row, index) => (
        <div key={index} className="flex flex-col gap-1.5">
          <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.5fr)_auto] items-center gap-2 sm:grid-cols-[9rem_minmax(0,1fr)_auto]">
            <Input
              aria-label={`Variable ${index + 1} name`}
              className="h-8 font-mono text-xs"
              value={row.key}
              placeholder="NAME"
              onChange={(e) => edit(index, { key: e.target.value })}
            />
            <Input
              aria-label={`Variable ${index + 1} value`}
              className="h-8 min-w-0 font-mono text-xs"
              value={row.value}
              placeholder="value"
              onChange={(e) => edit(index, { value: e.target.value })}
            />
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={`Remove variable ${index + 1}`}
              onClick={() => onChange(rows.filter((_, i) => i !== index))}
            >
              <X aria-hidden="true" />
            </Button>
          </div>
          <div className="flex flex-wrap gap-1.5 sm:pl-[9.5rem]">
            <Button type="button" size="sm" variant="outline" onClick={() => insert(index, "{overlay}")}>
              Overlay folder
            </Button>
            {repos.map((repo) => (
              <Button
                key={repo}
                type="button"
                size="sm"
                variant="outline"
                className="h-auto max-w-full whitespace-normal py-1 [overflow-wrap:anywhere]"
                onClick={() => insert(index, `{worktree:${repo}}`)}
              >
                {repo} worktree
              </Button>
            ))}
          </div>
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="w-fit"
        onClick={() => onChange([...rows, { key: "", value: "" }])}
      >
        <Plus aria-hidden="true" />
        Add variable
      </Button>
      {problem && <p className="text-xs text-destructive">{problem}</p>}
    </fieldset>
  );
}
