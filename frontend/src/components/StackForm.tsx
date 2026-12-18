import { useRef, useState, type ReactNode } from "react";
import { X } from "lucide-react";
import { api, type FileService, type Stack } from "@/lib/api";
import { basename, dirname, errorMessage } from "@/lib/format";
import { useAsync } from "@/lib/useAsync";
import { offeredProfiles } from "@/lib/stackSummary";
import { tagOptions, tagPaths } from "@/lib/tags";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Badge } from "@/components/ui/badge";
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from "@/components/ui/combobox";
import { Input } from "@/components/ui/input";
import { ComposeFilePicker } from "./ServerPathPicker";
import { Label } from "@/components/ui/label";
import { ServiceTagEditor } from "./ServiceTagEditor";
import { EndpointsEditor, endpointsOf, rowsAreValid, rowsOf } from "./EndpointsEditor";

type Props = {
  initial?: Stack;
  onSaved: () => void;
  onClose?: () => void;
};

export function StackForm({ initial, onSaved, onClose }: Props) {
  const [name, setName] = useState(initial?.name ?? "");
  const [projectName, setProjectName] = useState(initial?.projectName ?? "");
  const [composeHook, setComposeHook] = useState(initial?.composeHook ?? "");
  const [previewText, setPreviewText] = useState({ projectName, composeHook });
  const [files, setFiles] = useState<string[]>(initial?.composeFiles ?? []);
  const [profiles, setProfiles] = useState<string[]>(initial?.profiles ?? []);
  const [repoEdits, setRepoEdits] = useState(() => new Map(Object.entries(initial?.serviceRepos ?? {})));
  const [serviceTags, setServiceTags] = useState(() =>
    new Map(Object.entries(initial?.serviceTags ?? {}).map(([service, tags]) => [service, tagPaths(tags ?? [])])),
  );
  const [tagDrafts, setTagDrafts] = useState(() => new Map<string, string>());
  const [endpointRows, setEndpointRows] = useState(() => rowsOf(initial?.endpoints));
  const [endpointsOnly, setEndpointsOnly] = useState(initial?.endpointsOnly ?? false);
  // The server keeps a stack's endpoints when none are sent, so they are sent only once edited.
  const [endpointsEdited, setEndpointsEdited] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const repoNames = useAsync(api.repoNames).data ?? [];
  const compose = {
    id: initial?.id ?? "", name: name.trim(), projectName: projectName.trim(), composeFiles: files,
    profiles, ...(composeHook.trim() ? { composeHook: composeHook.trim() } : {}),
  };
  const discovery = useStackFiles({
    ...compose, projectName: previewText.projectName.trim(), composeHook: previewText.composeHook.trim(), serviceRepos: {},
  });
  const found = discovery.files;
  const services = found?.services ?? [];
  const serviceRepos = mappedRepos(repoEdits, found);
  const allServices = services.map((s) => s.name);
  const available = found?.profiles ?? [];
  const missingRepos =
    repoNames.length === 0
      ? []
      : allServices.flatMap((service) =>
          (serviceRepos.get(service) ?? []).filter((repo) => !repoNames.includes(repo)).map((repo) => ({ service, repo })),
        );

  const toggleRepo = (service: string, repo: string, on: boolean) => {
    setRepoEdits((prev) => {
      const current = serviceRepos.get(service) ?? [];
      const next = on ? [...current, repo] : current.filter((r) => r !== repo);
      return new Map(prev).set(service, next);
    });
  };

  const changeTagDraft = (service: string, draft: string) =>
    setTagDrafts((previous) => new Map(previous).set(service, draft));

  const tagSuggestions = tagOptions([...serviceTags.values()].flat());

  const addTag = (service: string, tag: string) =>
    setServiceTags((previous) => new Map(previous).set(service, tagPaths([...(previous.get(service) ?? []), tag])));

  const removeTag = (service: string, tag: string) =>
    setServiceTags((previous) => new Map(previous).set(service, (previous.get(service) ?? []).filter((value) => value !== tag)));

  const toggleProfile = (profile: string, checked: boolean) => {
    setProfiles((prev) => (checked ? [...prev, profile] : prev.filter((p) => p !== profile)));
  };

  const save = async (form: HTMLFormElement) => {
    setSaving(true);
    setError(null);
    try {
      const inspected = await discovery.inspect({ ...compose, serviceRepos: {} });
      if (!form.isConnected) return;
      await api.saveStack({
        ...compose,
        serviceRepos: Object.fromEntries(mappedRepos(repoEdits, inspected.files)),
        serviceTags: Object.fromEntries(
          [...new Set([...serviceTags.keys(), ...tagDrafts.keys()])]
            .map((service) => [service, tagPaths([...(serviceTags.get(service) ?? []), tagDrafts.get(service) ?? ""])] as const)
            .filter(([, tags]) => tags.length > 0),
        ),
        ...(endpointsEdited ? { endpoints: endpointsOf(endpointRows), endpointsOnly } : {}),
      });
      if (form.isConnected) onClose?.();
      onSaved();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  const offered = offeredProfiles(available, profiles);
  const canSave = name.trim() !== "" && files.length > 0 && !saving && rowsAreValid(endpointRows);

  return (
    <form
      className="flex flex-col gap-4"
      onChange={() => setError(null)}
      onSubmit={(e) => {
        e.preventDefault();
        if (canSave) void save(e.currentTarget);
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="stack-name">Name</Label>
        <Input id="stack-name" value={name} placeholder="For example, Main" onChange={(e) => setName(e.target.value)} />
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="stack-project">Compose project name</Label>
        <Input
          id="stack-project"
          value={projectName}
          placeholder="Folder of the first compose file"
          onChange={(e) => setProjectName(e.target.value)}
          onBlur={() => setPreviewText({ projectName, composeHook })}
        />
        <p className="text-xs text-muted-foreground">
          Matches Docker Compose's default. Change it only to reuse volumes that belong to another project name.
        </p>
      </div>

      <div className="flex flex-col gap-2">
        <div className="flex items-center justify-between gap-2">
          <Label>Compose files</Label>
          <ComposeFilePicker hasFiles={files.length > 0} onError={setError}
            onSelect={(picked) => setFiles((prev) => [...new Set([...prev, ...picked])])} />
        </div>
        {files.length === 0 ? (
          <p className="rounded-md border border-dashed px-3 py-4 text-center text-sm text-muted-foreground">
            No compose files chosen yet.
          </p>
        ) : (
          <ul className="flex flex-col gap-2">
            {files.map((f) => (
              <li key={f} className="flex min-w-0 items-center justify-between gap-3 rounded-md border px-3 py-2">
                <div className="min-w-0 flex-1">
                  <p className="truncate font-mono text-xs font-medium">{basename(f)}</p>
                  <p className="truncate font-mono text-[11px] text-muted-foreground" title={f}>
                    {dirname(f)}
                  </p>
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  aria-label={`Remove ${basename(f)}`}
                  onClick={() => setFiles(files.filter((x) => x !== f))}
                >
                  Remove
                </Button>
              </li>
            ))}
          </ul>
        )}
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="stack-compose-hook">Compose hook</Label>
        <Input
          id="stack-compose-hook"
          value={composeHook}
          placeholder="Optional shell command"
          onChange={(e) => setComposeHook(e.target.value)}
          onBlur={() => setPreviewText({ projectName, composeHook })}
        />
        <p className="text-xs text-muted-foreground">
          Runs from the first Compose file’s folder and returns extra files, environment variables, or credential commands as JSON.
        </p>
      </div>

      {files.length > 0 && (
        <fieldset className="flex flex-col gap-2">
          <legend className="mb-1 text-sm font-medium">Profiles</legend>
          {offered.length === 0 ? (
            <p className="text-sm text-muted-foreground">These files define no profiles. Their services always run.</p>
          ) : (
            <>
              <p className="text-xs text-muted-foreground">
                Services in a profile only run when its profile is ticked.
              </p>
              <div className="grid grid-cols-2 gap-x-6 gap-y-2">
                {offered.map((profile) => (
                  <div key={profile} className="flex min-w-0 items-center gap-2">
                    <Checkbox
                      id={`profile-${profile}`}
                      checked={profiles.includes(profile)}
                      onCheckedChange={(checked) => toggleProfile(profile, checked)}
                    />
                    <Label htmlFor={`profile-${profile}`} className="truncate font-mono text-xs">
                      {profile}
                    </Label>
                    {!available.includes(profile) && (
                      <span className="shrink-0 text-xs text-muted-foreground">not in these files</span>
                    )}
                  </div>
                ))}
              </div>
            </>
          )}
        </fieldset>
      )}

      {(allServices.length > 0 || Boolean(found?.skipped.length)) && (
        <fieldset className="flex flex-col gap-3">
          <legend className="mb-1 text-sm font-medium">Service repos and tags</legend>
          <p className="text-xs text-muted-foreground">
            Repo mappings tell overlays which services use their branches.
            Add tags to filter services in the Stack view. Use a slash for sub-tags, like <code>Platform/Database</code>.
          </p>
          {(found?.skipped ?? []).map((reason) => (
            <p key={reason} className="rounded-md bg-muted px-2 py-1 text-xs text-muted-foreground">
              Services from overlay {reason} are not listed, because its compose files could not be read.
            </p>
          ))}
          {missingRepos.length > 0 && (
            <p role="alert" className="rounded-md border border-amber-500/40 bg-amber-500/10 px-2 py-1.5 text-xs">
              {missingRepos.map(({ service, repo }) => (
                <span key={`${service}-${repo}`} className="block">
                  {service} runs from {repo}, which is not in the workspace. Overlays cannot use it.
                </span>
              ))}
            </p>
          )}
          <div className="flex flex-col">
            {services.map((svc) => (
              <ServiceSettingsRow
                key={svc.name}
                service={svc}
                chosen={serviceRepos.get(svc.name) ?? []}
                repos={repoNames}
                onAdd={(repo) => toggleRepo(svc.name, repo, true)}
                onRemove={(repo) => toggleRepo(svc.name, repo, false)}
              >
                <ServiceTagEditor
                  service={svc.name}
                  tags={serviceTags.get(svc.name) ?? []}
                  suggestions={tagSuggestions}
                  draft={tagDrafts.get(svc.name) ?? ""}
                  onChange={(draft) => changeTagDraft(svc.name, draft)}
                  onAdd={(tag) => addTag(svc.name, tag)}
                  onRemove={(tag) => removeTag(svc.name, tag)}
                />
              </ServiceSettingsRow>
            ))}
          </div>
        </fieldset>
      )}

      <EndpointsEditor
        rows={endpointRows}
        only={endpointsOnly}
        onChange={(rows) => { setEndpointRows(rows); setEndpointsEdited(true); }}
        onOnlyChange={(only) => { setEndpointsOnly(only); setEndpointsEdited(true); }}
      />

      <div className="sticky bottom-0 -mx-1 grid gap-2 border-t border-border bg-popover px-1 pt-3 pb-4">
        {(error ?? discovery.error) && (
          <p role="alert" className="max-h-[22dvh] overflow-y-auto rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm wrap-anywhere text-destructive">
            {error ?? discovery.error}
          </p>
        )}
        <div className="flex flex-wrap items-center justify-end gap-2">
          {onClose && (
            <Button type="button" variant="outline" onClick={onClose} disabled={saving}>
              Cancel
            </Button>
          )}
          <Button type="submit" disabled={!canSave}>
            {saving ? "Checking compose files…" : "Save stack"}
          </Button>
        </div>
      </div>
    </form>
  );
}

type StackFiles = Awaited<ReturnType<typeof api.describeFiles>>;
type Inspection = { key: string; files?: StackFiles; error?: string };

function composeInputsKey(stack: Stack) {
  return JSON.stringify([stack.id, stack.composeFiles, stack.projectName, stack.composeHook ?? "", stack.profiles]);
}

function useStackFiles(preview: Stack) {
  const latest = useRef<{ key: string; result: Promise<Inspection> } | null>(null);
  const inspect = (stack: Stack) => {
    const key = composeInputsKey(stack);
    if (latest.current?.key !== key) {
      const result = api.describeFiles(stack).then(
        (files) => ({ key, files }),
        (error: unknown) => ({ key, error: errorMessage(error) }),
      );
      latest.current = { key, result };
    }
    return latest.current.result;
  };
  const key = composeInputsKey(preview);
  const { data } = useAsync(() => inspect(preview), key);
  return { ...(data?.key === key ? data : undefined), inspect };
}

function mappedRepos(edits: Map<string, string[]>, files?: StackFiles) {
  if (!files) return edits;
  const mappings = new Map(files.skipped.length ? edits : undefined);
  for (const { name, suggested } of files.services) {
    const repos = edits.get(name) ?? (suggested.length ? suggested : undefined);
    if (repos) mappings.set(name, repos);
  }
  return mappings;
}

type RowProps = {
  service: FileService;
  chosen: string[];
  repos: string[];
  onAdd: (repo: string) => void;
  onRemove: (repo: string) => void;
  children: ReactNode;
};

function ServiceSettingsRow({ service: svc, chosen, repos, onAdd, onRemove, children }: RowProps) {
  const service = svc.name;
  const free = repos.filter((repo) => !chosen.includes(repo));
  const hint =
    chosen.length === 0 && svc.suggested.length === 0
      ? svc.built
        ? "No matching repo found for this build."
        : "Add a repo if this service mounts local code."
      : null;
  return (
    <div className="grid items-start gap-3 border-b py-2.5 last:border-b-0 sm:grid-cols-[minmax(0,12rem)_1fr]">
      <div className="min-w-0 pt-1">
        <span className="block wrap-anywhere font-mono text-xs font-medium">{service}</span>
        {svc.overlay && <span className="mt-0.5 block text-xs text-muted-foreground">Only in overlay {svc.overlay}</span>}
        {hint && <span className="mt-0.5 block text-xs text-muted-foreground">{hint}</span>}
      </div>
      <div className="flex min-w-0 flex-col items-start gap-1.5">
        {chosen.length > 0 && (
          <div className="flex flex-wrap gap-1.5">
            {chosen.map((repo) => (
              <Badge key={repo} variant="secondary" className="max-w-full gap-1 pr-1 font-mono text-xs">
                <span className="truncate" title={repo}>{repo}</span>
                <button
                  type="button"
                  aria-label={`Remove ${repo} from ${service}`}
                  onClick={() => onRemove(repo)}
                  className="shrink-0 rounded-sm p-0.5 hover:bg-foreground/10"
                >
                  <X aria-hidden="true" className="size-3" />
                </button>
              </Badge>
            ))}
          </div>
        )}
        <Combobox
          items={free}
          value={null}
          onValueChange={(next) => {
            if (typeof next === "string" && next) onAdd(next);
          }}
        >
          <ComboboxInput placeholder="Add repo" aria-label={`Add a repo to ${service}`} className="h-7 w-full max-w-56 text-xs" />
          <ComboboxContent>
            <ComboboxEmpty>No repos left to add.</ComboboxEmpty>
            <ComboboxList>
              {(repo: string) => (
                <ComboboxItem key={repo} value={repo} className="font-mono text-xs">
                  {repo}
                </ComboboxItem>
              )}
            </ComboboxList>
          </ComboboxContent>
        </Combobox>
        {children}
      </div>
    </div>
  );
}
