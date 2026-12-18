import { useState } from "react";
import { api, type Overlay, type OverlayRepo, type OverlayStep } from "@/lib/api";
import { useAsync } from "@/lib/useAsync";
import { useActions } from "@/lib/actions";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { ArrowDown, ArrowUp, ChevronRight, Plus, Trash2, X } from "lucide-react";
import { BranchPicker } from "./BranchPicker";

type Props = {
  trigger: string;
  title: string;
  overlay?: Overlay;
  onSaved: () => void;
};

export function OverlayDialog({ trigger, title, overlay, onSaved }: Props) {
  const { perform } = useActions();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState(overlay?.id ?? "");
  const [repos, setRepos] = useState(() => new Map<string, OverlayRepo>());
  const [env, setEnv] = useState<EnvRow[]>([]);
  const [repoQuery, setRepoQuery] = useState("");
  const names = useAsync(() => (open ? api.repoNames() : Promise.resolve([])), open ? "open" : "closed");

  const reset = () => {
    setName(overlay?.id ?? "");
    setRepos(new Map((overlay?.repos ?? []).map((r) => [r.repo, r])));
    setEnv(Object.entries(overlay?.env ?? {}).map(([key, value]) => ({ key, value })));
  };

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
    (overlay ? true : name.trim() !== "") &&
    picked.length > 0 &&
    picked.every((r) => r.branch !== "") &&
    envProblem === null;

  const save = async () => {
    if (typeof variables === "string") return;
    if (await perform(api.saveOverlay(overlay?.id ?? "", name.trim(), picked.map(trimScripts), variables))) {
      setOpen(false);
      onSaved();
    }
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (next) reset();
      }}
    >
      <DialogTrigger render={<Button variant={overlay ? "outline" : "default"} size={overlay ? "sm" : "default"} />}>
        {!overlay && <Plus aria-hidden="true" />}
        {trigger}
      </DialogTrigger>
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <div className="flex flex-col gap-4">
          {!overlay && (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="overlay-name">Name</Label>
              <Input
                id="overlay-name"
                value={name}
                placeholder="For example, new-checkout"
                onChange={(e) => setName(e.target.value)}
              />
            </div>
          )}
          <fieldset className="flex flex-col gap-4">
            <legend className="mb-1 text-sm font-medium">Repos and branches</legend>
            {names.error && <p className="text-sm text-destructive">{names.error}</p>}
            <Input
              aria-label="Search repos"
              type="search"
              className="h-8 text-xs"
              placeholder="Search repos"
              value={repoQuery}
              onChange={(e) => setRepoQuery(e.target.value)}
            />
            {(names.data ?? [])
              .filter((repo) => repos.has(repo) || repo.toLowerCase().includes(repoQuery.trim().toLowerCase()))
              .map((repo) => {
              const current = repos.get(repo);
              return (
                <div key={repo} className="grid grid-cols-[minmax(0,14rem)_1fr] items-start gap-3">
                  <div className="flex min-w-0 items-center gap-2 pt-2">
                    <Checkbox id={`repo-${repo}`} checked={Boolean(current)} onCheckedChange={(checked) => toggle(repo, checked)} />
                    <Label htmlFor={`repo-${repo}`} className="break-all font-mono text-xs">
                      {repo}
                    </Label>
                  </div>
                  {current ? (
                    <div className="flex flex-col gap-2">
                      <BranchPicker
                        repo={repo}
                        value={current.branch}
                        onChange={(branch) => update(repo, { branch })}
                      />
                      <Scripts repo={repo} current={current} onChange={(patch) => update(repo, patch)} />
                    </div>
                  ) : (
                    <span className="pt-2 text-xs text-muted-foreground">Not included</span>
                  )}
                </div>
              );
            })}
          </fieldset>
          <EnvEditor rows={env} repos={picked.map((r) => r.repo)} onChange={setEnv} problem={envProblem} />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button onClick={save} disabled={!canSave}>
            {overlay ? "Save overlay" : "Create overlay"}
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
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-1 text-sm font-medium">Environment</legend>
      <p className="text-xs text-muted-foreground">
        Set for this overlay's steps and the services it recreates. Canonical services never see them. Use the buttons for paths in the overlay.
      </p>
      {rows.map((row, index) => (
        <div key={index} className="flex flex-col gap-1.5">
          <div className="grid grid-cols-[9rem_minmax(0,1fr)_auto] items-center gap-2">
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
          <div className="flex flex-wrap gap-1.5 pl-[9.5rem]">
            <Button type="button" size="sm" variant="outline" onClick={() => insert(index, "{overlay}")}>
              Overlay folder
            </Button>
            {repos.map((repo) => (
              <Button
                key={repo}
                type="button"
                size="sm"
                variant="outline"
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
