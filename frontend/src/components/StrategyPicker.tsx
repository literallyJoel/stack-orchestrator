import { useState } from "react";
import { useAsync } from "@/lib/useAsync";
import { api, type Stack } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Select } from "./Select";

/**
 * The swap strategy of each of a stack's services, picked from the running
 * plugins' strategies. Hidden while there is none to pick and none picked.
 */
export function StrategyPicker({ stack, onChanged }: { stack: Stack; onChanged: () => void }) {
  const [error, setError] = useState<string | null>(null);
  const { data } = useAsync(
    async () => ({ id: stack.id, view: await api.stackStrategies(stack.id) }),
    stack,
  );
  const view = data?.id === stack.id ? data.view : undefined;
  if (!view?.services.some((s) => s.plugin || s.choices.length > 0)) return null;

  const save = async (change: Promise<void>) => {
    setError(null);
    try {
      await change;
      onChanged();
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  return (
    <Dialog>
      <DialogTrigger render={<Button variant="outline" size="sm" />}>Strategies</DialogTrigger>
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Strategies for {stack.name}</DialogTitle>
          <DialogDescription>How Start replaces each service’s containers. Recreate stops the old ones before the new ones start.</DialogDescription>
        </DialogHeader>
        {view.services.map((s) => (
          <div key={s.service} className="grid grid-cols-1 gap-1">
            <Label htmlFor={`strategy-${s.service}`} className="font-mono leading-snug">{s.service}</Label>
            <Select
              id={`strategy-${s.service}`}
              aria-describedby={`requirements-${s.service}`}
              value={s.plugin}
              onChange={(plugin) => void save(api.setStrategy(stack.id, s.service, plugin))}
            >
              <option value="">Recreate</option>
              {s.plugin && !s.choices.some((c) => c.plugin === s.plugin) && <option value={s.plugin}>{s.plugin}</option>}
              {s.choices.map((c) => (
                <option key={c.plugin} value={c.plugin} disabled={c.missing.length > 0}>{c.name}</option>
              ))}
            </Select>
            <div id={`requirements-${s.service}`} className="text-xs text-muted-foreground empty:hidden">
              {s.choices.filter((c) => c.missing.length > 0).map((c) => (
                <p key={c.plugin}>{c.name} needs {c.missing.join(" and ")}.</p>
              ))}
              {s.unavailable && <p>{s.unavailable}.</p>}
            </div>
          </div>
        ))}
        <label className="flex cursor-pointer items-start gap-2">
          <Checkbox className="mt-0.5" checked={view.fallback} onCheckedChange={(on) => void save(api.setStrategyFallback(stack.id, on))} />
          <span className="text-sm">Use recreate without asking when a service’s strategy can’t run</span>
        </label>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      </DialogContent>
    </Dialog>
  );
}
