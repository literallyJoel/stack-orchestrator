# Deploy phase event

Version: 0.1.0

The `deploy` plugin sends the apps `deploy.phase` each time a swap strategy it
contributes reaches a `swap.*` point of a service, and again when the gates
there have answered, so a rollout can be followed live. Its UI listens for it
with `onEvent`. Plugins do not need to handle it.

```ts
type PhaseEvent = {
  stack: string; // the stack's ID
  job: string; // the job the swap runs in, which is the rollout's
  service: string;
  // The point reported: swap.beforeSwitch, swap.started, swap.healthy,
  // swap.afterSwitch or swap.stopped, in the order the strategy reaches them.
  point: string;
  // "running" while the point's gates run, then "passed" or "refused".
  status: "running" | "passed" | "refused";
  reason?: string; // why a gate refused
};
```

The core runs a point's gates as one step, so the event reports the point's
answer, not each gate's: a refusal's `reason` names the gate that stopped it.
A stack with no running containers has nothing to swap, so its rollout sends
no phases; its progress is the job's log.
