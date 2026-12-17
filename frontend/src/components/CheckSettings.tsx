import { useRef, useState, type FormEvent } from "react";
import { api, type CheckDefinition, type CheckFix, type Stack } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";

export function CheckSettings({ stack, disabled }: { stack: Stack; disabled?: boolean }) {
  const { onChanged } = useActions();
  const [open, setOpen] = useState(false);
  const original = useRef<CheckDefinition[]>([]);
  const [checks, setChecks] = useState<CheckDefinition[]>([]);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const update = (index: number, patch: Partial<CheckDefinition>) => {
    setChecks((current) => current.map((check, i) => i === index ? { ...check, ...patch } : check));
  };
  const updateFix = (check: CheckDefinition, index: number, option: number, patch: Partial<CheckFix>) => {
    update(index, { fixes: check.fixes?.map((fix, i) => i === option ? { ...fix, ...patch } : fix) });
  };
  const save = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setSaving(true);
    setError(null);
    try {
      await api.editChecks(stack.id, original.current, checks.map((check) => ({
        ...check,
        id: check.id.trim(),
        name: check.name.trim(),
        fixes: check.fixes?.map((fix) => ({ ...fix, id: fix.id.trim(), label: fix.label.trim() })),
      })));
      setOpen(false);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setSaving(false);
      onChanged();
    }
  };

  return (
    <Dialog open={open} onOpenChange={(show) => {
      if (saving) return;
      if (show) {
        original.current = stack.checks ?? [];
        setChecks(original.current);
        setError(null);
      }
      setOpen(show);
    }}>
      <DialogTrigger render={<Button variant="outline" disabled={disabled} />}>Configure checks</DialogTrigger>
      <DialogContent className="flex max-h-[calc(100dvh-2rem)] flex-col overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Configure checks</DialogTitle>
          <DialogDescription>
            Commands run from the first Compose file’s folder. Exit 0 means the check passed.
          </DialogDescription>
        </DialogHeader>
        <form
          id="check-settings"
          className="-mx-1 flex min-h-24 scroll-py-3 flex-col gap-3 overflow-y-auto p-1"
          onFocus={(event) => event.target.scrollIntoView?.({ block: "nearest" })}
          onSubmit={(event) => void save(event)}
        >
          {checks.map((check, index) => {
            const key = `check-${index}`;
            return (
              <fieldset key={key} className="flex flex-col gap-2 rounded-md border p-3">
                <div className="grid gap-2 sm:grid-cols-2">
                  <div className="space-y-1">
                    <Label htmlFor={key + "-name"}>Name</Label>
                    <Input id={key + "-name"} value={check.name} onChange={(event) => update(index, { name: event.target.value })} required />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={key + "-id"}>ID</Label>
                    <Input id={key + "-id"} value={check.id} placeholder="docker-ready" onChange={(event) => update(index, { id: event.target.value })} required />
                  </div>
                </div>
                <Label htmlFor={key + "-run"}>Check command</Label>
                <Textarea id={key + "-run"} className="font-mono" value={check.run} onChange={(event) => update(index, { run: event.target.value })} required />
                <Label htmlFor={key + "-hint"}>Guidance if the check fails</Label>
                <Input id={key + "-hint"} value={check.hint ?? ""} onChange={(event) => update(index, { hint: event.target.value })} />
                <div className="flex flex-col gap-2">
                  {(check.fixes ?? []).map((fix, option) => {
                    const fixKey = `${key}-fix-${option}`;
                    return (
                      <fieldset key={fixKey} className="grid gap-2 rounded-md border p-2">
                        <div className="grid gap-2 sm:grid-cols-2">
                          <div className="space-y-1">
                            <Label htmlFor={fixKey + "-label"}>Fix label</Label>
                            <Input id={fixKey + "-label"} value={fix.label} onChange={(event) => updateFix(check, index, option, { label: event.target.value })} required />
                          </div>
                          <div className="space-y-1">
                            <Label htmlFor={fixKey + "-id"}>Fix ID</Label>
                            <Input id={fixKey + "-id"} value={fix.id} onChange={(event) => updateFix(check, index, option, { id: event.target.value })} required />
                          </div>
                        </div>
                        <Label htmlFor={fixKey + "-run"}>Fix command</Label>
                        <Textarea id={fixKey + "-run"} className="font-mono" value={fix.run} onChange={(event) => updateFix(check, index, option, { run: event.target.value })} required />
                        <Button type="button" size="sm" variant="ghost" className="justify-self-end" onClick={() => update(index, { fixes: check.fixes?.filter((_, i) => i !== option) })}>
                          Remove fix
                        </Button>
                      </fieldset>
                    );
                  })}
                  <Button type="button" size="sm" variant="outline" className="self-start" onClick={() => update(index, { fixes: [...(check.fixes ?? []), { id: "", label: "", run: "" }] })}>
                    Add fix option
                  </Button>
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Label>
                    <Checkbox checked={check.warning ?? false} onCheckedChange={(value) => update(index, { warning: value === true })} />
                    Report failure as a warning
                  </Label>
                  <Button type="button" size="sm" variant="ghost" onClick={() => setChecks((current) => current.filter((_, i) => i !== index))}>
                    Remove check
                  </Button>
                </div>
              </fieldset>
            );
          })}
          <Button type="button" variant="outline" className="self-start" onClick={() => setChecks([...checks, { id: "", name: "", run: "" }])}>
            Add check
          </Button>
        </form>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => setOpen(false)} disabled={saving}>Cancel</Button>
          <Button type="submit" form="check-settings" disabled={saving}>{saving ? "Saving…" : "Save checks"}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
