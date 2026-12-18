import { can } from "@/lib/host";
import { CheckIcon } from "lucide-react";
import type { SettingsView } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { WorkspaceControl } from "./WorkspaceControl";
import { StackForm } from "./StackForm";
import { placementKey, usePlacements } from "@/plugins/placements";
import { Placement } from "@/plugins/Slot";

type StepState = "done" | "current" | "upcoming" | "optional";

type Props = {
  settings: SettingsView;
};

export function SetupView({ settings }: Props) {
  const { onChanged } = useActions();
  const workspaceDone = settings.workspaceRoot !== "";
  const optional: StepState = workspaceDone ? "optional" : "upcoming";
  // Plugins' steps fall between the app's by order (ui-sdk.md, setup.step).
  const steps: { order: number; draw: (number: number) => React.ReactNode }[] = [
    {
      order: 100,
      draw: (number) => (
        <Step key="workspace" number={number} title="Choose your workspace folder"
          description="The folder that contains your git repositories. Your stack settings are saved inside it."
          state={workspaceDone ? "done" : "current"}>
          <WorkspaceControl root={settings.workspaceRoot} />
        </Step>
      ),
    },
    {
      order: 300,
      draw: (number) => (
        <Step key="stack" number={number} title="Add your first stack"
          description="Choose the compose files that run your stack. Compose checks them before they are saved."
          state={workspaceDone ? "current" : "upcoming"}>
          <StackForm key={settings.workspaceRoot} onSaved={onChanged} />
        </Step>
      ),
    },
    ...usePlacements("setup.step").map((p) => ({
      order: p.order ?? 100,
      draw: (number: number) => (
        <Step key={placementKey(p)} number={number} title={p.label} description={p.description} state={optional}>
          <Placement placement={p} props={{}} />
        </Step>
      ),
    })),
  ];

  if (!can("SettingsService.SaveStack")) return <p>An administrator needs to finish setting up this workspace.</p>;

  return (
    <section className="mx-auto flex w-full max-w-2xl flex-col gap-4">
      <div className="flex flex-col gap-1">
        <h1 className="page-title">Set up Stack Orchestrator</h1>
        <p className="text-sm text-muted-foreground">
          A few steps. Your repositories are not changed.
        </p>
      </div>
      {steps.sort((a, b) => a.order - b.order).map((step, i) => step.draw(i + 1))}
    </section>
  );
}

function Step({
  number,
  title,
  description,
  state,
  children,
}: {
  number: number;
  title: string;
  description: string;
  state: StepState;
  children: React.ReactNode;
}) {
  const badge =
    state === "done" ? (
      <Badge variant="secondary">Done</Badge>
    ) : state === "current" ? (
      <Badge>Next</Badge>
    ) : state === "optional" ? (
      <Badge variant="outline">Optional</Badge>
    ) : (
      <Badge variant="outline">Later</Badge>
    );

  return (
    <Card className={state === "upcoming" ? "opacity-60" : undefined}>
      <CardHeader>
        <div className="flex items-center justify-between gap-3">
          <CardTitle className="flex items-center gap-3 text-base">
            <span className="flex size-6 shrink-0 items-center justify-center rounded-full border text-xs font-medium">
              {state === "done" ? <CheckIcon className="size-3.5" aria-label="Complete" /> : number}
            </span>
            {title}
          </CardTitle>
          {badge}
        </div>
        <CardDescription className="sm:pl-9">{description}</CardDescription>
      </CardHeader>
      {state !== "upcoming" && <CardContent className="sm:ml-9">{children}</CardContent>}
    </Card>
  );
}
