# Deploy step point

Version: 0.1.0

Deprecation: a deprecated call, argument or field keeps working for at least
one minor release after the one that deprecates it, and logs a warning each
time it is used.

The extension point `deploy.step` lets a plugin add steps to the `deploy`
plugin's rollouts, such as writing a release file before the build or
announcing a rollout once it is done. The `deploy` plugin owns it and is the
only caller of its calls.

A step that must happen at a phase of a service's swap, such as running
migrations before traffic moves, is a gate at that `swap.*` point instead
([Gates](../../../docs/plugins/core-api.md#gates)): gates run for every start of the stack, not only
rollouts.

The point is additive: every running plugin that contributes it with a range
allowing 0.1.0 runs at each stage, one at a time, in the order the core lists
them.

## Contributing

```json
{
  "dependencies": { "required": ["deploy"] },
  "contributes": [{ "point": "deploy.step", "version": "^0.1.0" }]
}
```

The plugin serves the call below as a method named `deploy.step.Run`, which it
does not list in `methods`. It reaches the plugin from the `deploy` plugin
through the core ([Extension points](../../../docs/plugins/core-api.md#extension-points)).

## Calls

```ts
type Rollout = {
  stack: string; // the stack's ID
  kind: "rollout" | "rollback";
  // The git ref rolled out. For a rollback, the ref of the rollout whose
  // images it went back to, when there was one.
  ref?: string;
  commits?: { [repo: string]: string }; // the commit each repo is at
  job: string; // the rollout's running job
  status: "running" | "succeeded" | "failed";
  error?: string;
  startedAt: string;
  endedAt: string; // the zero time, 0001-01-01T00:00:00Z, while running
  // The images, by ID, the stack's services ran before, which a rollback
  // goes back to.
  previous?: { [service: string]: string };
};

type StepRequest = {
  stage: "beforeBuild" | "afterRollout";
  rollout: Rollout; // as it stands at the stage, still running
};
```

| Call | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `deploy.step.Run` | `request: StepRequest` | `null` | At `beforeBuild`, any error stops the rollout, with the error as the reason. At `afterRollout`, the error is written into the job and the rollout still succeeds. |

| Stage | When |
| --- | --- |
| `beforeBuild` | A rollout has checked out `rollout.ref` in the stack's repos and not built yet. Nothing the stack runs has changed. Rollbacks do not build, so they skip it. |
| `afterRollout` | A rollout or rollback has started the stack with its new images. |

- **Output.** A step writes its output into the rollout's job with
  `jobs.log(rollout.job, line)`, as it runs.
- **Records.** `deploy.Status` and `deploy.History` return the same
  `Rollout` objects.
