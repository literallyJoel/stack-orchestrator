# Handoff provider point

Version: 0.1.0

Deprecation: a deprecated call, argument, field or prop keeps working for at
least one minor release after the one that deprecates it, and logs a warning
each time it is used.

The extension point `handoff.provider` lets a plugin take handoffs: repo work
the app hands to an agent, such as T3 Code. The `handoff` plugin owns it and is
the only caller of its calls. The plugin's own provider, beside the point's
contributors, is the command-line agents of the `agents` plugin.

The point is additive: every running plugin that contributes it with a range
allowing 0.1.0 is a provider. A provider's ID is its plugin ID, which the
handoff settings save as the default or a backup provider. A saved provider
stays saved while its plugin is off.

## Contributing

```json
{
  "dependencies": { "optional": ["handoff"] },
  "contributes": [{ "point": "handoff.provider", "version": "^0.1.0" }]
}
```

The plugin serves the calls below as methods named `handoff.provider.<Call>`,
which it does not list in `methods`. They reach it from the `handoff` plugin
through the core ([Extension points](../../../docs/plugins/core-api.md#extension-points)).

## Calls

```ts
type Mode = { value: string; label: string }; // a run mode, as handoff.Overview lists them

type Status = {
  name: string; // shown in the app, such as "T3 Code"
  installed: boolean; // false leaves the provider out of the list
  ready: boolean; // it can take a handoff now
  reason: string; // why it is not ready, such as "Connect in Settings → T3 Code"
};

type Options = {
  modes: Mode[]; // the run modes it allows, from most restrictive
  choice: any; // the saved choice, which the form starts from
  [field: string]: any; // the provider's own, for its handoff.providerOptions fields
};

type StartRequest = {
  title: string;
  repoPath: string; // the repo folder to work in
  runtimeMode: string;
  // True when the user chose the mode for this run, which is then kept as
  // chosen. Otherwise it is the saved mode, which the provider may lower to
  // what it allows.
  modeChosen: boolean;
  // The choice from the provider's handoff.providerOptions fields. null when
  // the provider is a backup, or nothing was chosen: its saved choice applies.
  choice: any | null;
};

type Attempt = {
  label: string; // shown in the job's output, such as "T3 Code (gpt-5)"
  data: any; // the provider's own, passed back to Run
};

type RunResult = {
  outcome: "finished" | "failed" | "stopped" | "unconfirmed";
  error?: string; // for failed and unconfirmed
};
```

| Call | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `Status` | — | `Status` | Any error lists the provider as not ready, with the error as the reason |
| `Options` | `repoPath: string` | `Options` | Shown in the handoff form |
| `Start` | `request: StartRequest` | `Attempt[]` | The provider cannot take the handoff; the message says why |
| `Run` | `data: any, message: string, job: string` | `RunResult` | Treated as `unconfirmed` |

- **`Status`** is asked whenever the app lists the providers, so it should be
  quick and change nothing.
- **`Options`** is what a handoff of the repo can choose from. The `handoff`
  plugin reads only `modes`, which the form offers as the run modes, and
  `choice`, which the form starts from and which `Start` receives when the
  provider has no `handoff.providerOptions` placement. It passes the whole
  result to the provider's placement as `options`, and reads no other field in
  any 1.x version, so every other name is the provider's own.
- **`Start`** plans the handoff when the user starts it, before its job: one
  attempt per run it would make, in order, such as the chosen model and then
  its backup models. It runs nothing, but may set up what the runs need, such
  as adding the repo to the provider as a project, which is why that waits for
  `Start` rather than happening in the form. An error refuses the handoff when
  the provider is the only one, and otherwise skips the provider with the
  error in the job's output. Return at least one attempt, or an error.
- **`Run`** runs one attempt, inside the handoff's job, and returns when the run
  ends. `data` is the attempt's, `message` is what to send the agent (the
  user's prompt, the handoff's rules, and a note about earlier failed attempts
  on later ones), and `job` is the handoff's job ID. Write progress into the job
  with the core API's `jobs.log`. When the user cancels the job, the `handoff`
  plugin cancels the call and the core sends the provider `$/cancelRequest`;
  stop the run.

`Start` and `Run` are separate calls because an attempt cannot cross the
process boundary as a function: `Start` returns each attempt as data, and the
`handoff` plugin passes it back to `Run` when the attempt's turn comes.

The outcome decides what the `handoff` plugin does next:

| Outcome | Meaning | Next |
| --- | --- | --- |
| `finished` | The agent finished | The handoff succeeds |
| `failed` | The run did not start, or it ended in a failure | The next attempt, or the next provider's, is told about it and tried |
| `stopped` | The user stopped the run in the provider | No backup is tried; the handoff ends |
| `unconfirmed` | The run may still be going, for example contact was lost after launching | No backup is tried, since it would work on the same checkout; the handoff fails with `error` |

A `Run` call that fails, such as when the plugin stops during it, counts as
`unconfirmed`, since the `handoff` plugin cannot tell whether the run started.

## Fields in the handoff form

The `handoff` plugin defines the UI slot `handoff.providerOptions` with the
point. A plugin fills it with a placement, listing `handoff` in
`dependencies` as for the point. Once `Options` has loaded, the handoff form
draws the placements of the provider plugin the user chose, above the run
mode, where a command-line agent's model field goes. Its props:

```ts
type ProviderOptionsProps = {
  provider: string; // the provider's ID, the plugin's own
  repo: { name: string; path: string };
  options: Options; // the provider's Options for this repo
  choice: any; // the current choice, options.choice until changed
  onChange: (choice: any) => void; // sets the choice Start receives
};
```

The `handoff` plugin does not read the choice. Without a placement, `Start`
receives `options.choice`.
