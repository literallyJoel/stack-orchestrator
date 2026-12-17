import { useState } from "react";
import { useAsync } from "@/lib/useAsync";
import { ArrowDown, ArrowUp } from "lucide-react";
import { api, type GatePoint, type Stack } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";

/**
 * The order plugins' gates run in for a stack, at each point that has any,
 * which the user can change. Hidden while no running plugin has gates.
 */
export function GateOrder({ stack, onChanged }: { stack: Stack; onChanged: () => void }) {
  const [error, setError] = useState<string | null>(null);
  const { data } = useAsync(
    async () => ({ id: stack.id, points: await api.stackGates(stack.id) }),
    JSON.stringify([stack.id, stack.gateOrder]),
  );
  const points = data?.id === stack.id ? data.points : [];
  if (points.length === 0) return null;

  const save = async (point: string, plugins: string[]) => {
    setError(null);
    try {
      await api.setGateOrder(stack.id, point, plugins);
      onChanged();
    } catch (e) {
      setError(errorMessage(e));
    }
  };
  const move = ({ point, gates }: GatePoint, from: number, to: number) => {
    const plugins = gates.map((gate) => gate.plugin);
    plugins.splice(to, 0, ...plugins.splice(from, 1));
    void save(point, plugins);
  };

  return (
    <Dialog>
      <DialogTrigger render={<Button variant="outline" size="sm" />}>Gates</DialogTrigger>
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Gates for {stack.name}</DialogTitle>
          <DialogDescription>Plugins check each step in this order. If one refuses, the step stops.</DialogDescription>
        </DialogHeader>
        {points.map((point) => (
          <section key={point.point} className="grid gap-2" aria-label={point.point}>
            <div className="flex items-center justify-between gap-2">
              <h3 className="font-mono text-sm font-bold">{point.point}</h3>
              {(stack.gateOrder?.[point.point]?.length ?? 0) > 0 && (
                <Button size="sm" variant="ghost" onClick={() => void save(point.point, [])}>Use the plugins’ order</Button>
              )}
            </div>
            <ol className="grid gap-1">
              {point.gates.map((gate, index) => (
                <li key={gate.plugin} className="flex items-center justify-between gap-2 rounded-md border px-3 py-1 text-sm">
                  {gate.name}
                  {point.gates.length > 1 && (
                    <span className="flex gap-1">
                      <Button size="icon-sm" variant="ghost" aria-label={`Run ${gate.name} earlier`} disabled={index === 0} onClick={() => move(point, index, index - 1)}>
                        <ArrowUp aria-hidden="true" />
                      </Button>
                      <Button size="icon-sm" variant="ghost" aria-label={`Run ${gate.name} later`} disabled={index === point.gates.length - 1} onClick={() => move(point, index, index + 1)}>
                        <ArrowDown aria-hidden="true" />
                      </Button>
                    </span>
                  )}
                </li>
              ))}
            </ol>
          </section>
        ))}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      </DialogContent>
    </Dialog>
  );
}
