# Plugin manifest

Version: 0.1.0

[Plugin development guide](README.md)

Deprecation: a deprecated method, argument, event, field or prop keeps working
for at least one minor release after the one that deprecates it, and logs a
warning each time it is used.

Every plugin has a `plugin.json` at its root. The core reads it before starting
anything, so it can check compatibility, route methods, list MCP tools and draw
UI placeholders while the plugin is stopped. The manifest is part of the plugin
protocol and shares its version ([Versions](protocol.md#versions)).
The [JSON Schema](manifest.schema.json) specifies the file format. This guide
explains the fields and the rules the schema cannot check.

## Example

```json
{
  "id": "t3",
  "name": "T3 Code",
  "version": "0.1.0",
  "description": "Hand repo work to T3 Code threads.",
  "contracts": { "protocol": "^0.1.0", "coreApi": "^0.1.0", "uiSdk": "^0.1.0" },
  "capabilities": ["annotations", "secrets"],
  "dependencies": { "optional": ["handoff", { "id": "mcp", "version": "^0.1.0" }] },
  "features": [
    { "id": "handoffs", "label": "Handoffs to T3 threads", "plugins": ["handoff"] },
    { "id": "agentLink", "label": "Agents link their threads", "plugins": ["mcp"] }
  ],
  "server": { "command": ["bin/t3"] },
  "methods": [
    { "name": "t3.Status", "description": "The connection as the UI shows it.", "readOnly": true },
    { "name": "t3.Options", "params": [{ "name": "repoPath", "schema": { "type": "string" } }] }
  ],
  "settings": {
    "type": "object",
    "properties": {
      "baseUrl": { "type": "string", "title": "T3 address", "default": "http://127.0.0.1:3773" }
    }
  },
  "annotations": {
    "t3.thread": {
      "type": "object",
      "properties": { "environmentId": { "type": "string" }, "threadId": { "type": "string" } },
      "required": ["environmentId", "threadId"]
    }
  },
  "mcp": {
    "tools": [
      {
        "name": "t3.link_thread",
        "description": "Link your T3 Code thread to an overlay.",
        "input": {
          "type": "object",
          "properties": { "overlayId": { "type": "string" }, "threadLink": { "type": "string" } },
          "required": ["overlayId", "threadLink"]
        },
        "badge": "reversible",
        "feature": "agentLink"
      }
    ]
  },
  "contributes": [{ "point": "handoff.provider", "version": "^0.1.0" }],
  "ui": {
    "placements": [
      { "id": "connection", "slot": "settings.section", "category": "agents", "label": "T3 Code", "component": "ConnectionCard" },
      { "id": "thread", "slot": "overlay.actions", "label": "Open thread", "component": "OpenThread" },
      { "id": "handoffFields", "slot": "handoff.providerOptions", "label": "T3 Code", "component": "HandoffFields", "feature": "handoffs" }
    ]
  }
}
```

## Fields

| Field | Required | Meaning |
| --- | --- | --- |
| `id` | Yes | Lowercase letters, digits and single hyphens, up to 32 characters. Every name the plugin defines starts with it. It may not be a core API namespace (`annotations`, `approvals`, `checks`, `clients`, `compose`, `env`, `events`, `forward`, `jobs`, `logging`, `messages`, `overlays`, `plugins`, `points`, `repos`, `secrets`, `settings`, `stacks`, `stats`, `swap`, `tags`, `tools`, `workspace`), a desktop API namespace (`keychain`, `menu`, `notifications`, `open`, `prompt`, `server`), or `core` or `plugin`. |
| `name` | Yes | Shown in Settings |
| `version` | Yes | The plugin's semver version, without a leading `v` |
| `description` | No | One sentence, shown in Settings |
| `contracts` | Yes | A semver range for each contract the plugin uses: `protocol` always, `coreApi` when it has a server part, `desktopApi` when it has a desktop part, `uiSdk` when it has `ui` |
| `capabilities` | No | Core API namespaces the plugin needs beyond the base set (see below) |
| `dependencies` | No | `required` and `optional` lists of plugins: each a plugin ID, or `{id, version}` with a semver range |
| `features` | No | Parts of the plugin that work only while optional dependencies run (see "Features") |
| `server` | With a server part | `command`: the program and its arguments. The program's path is relative to the plugin's root; on Windows the core adds `.exe` when the path has no extension. |
| `desktop` | With a desktop part | `command`, as for `server`: the program the desktop app runs on the user's computer; `methods`, the desktop part's methods (see "Desktop part") |
| `methods` | No | The server part's methods, which apps and the CLI may call |
| `settings` | No | A JSON Schema for the plugin's settings object |
| `annotations` | No | A JSON Schema for each annotation key the plugin writes |
| `mcp.tools` | No | Tools offered to agents |
| `extensionPoints` | No | Points this plugin owns, which other plugins fill |
| `contributes` | No | Points this plugin fills |
| `gates` | No | Where the plugin's gates run, which contribute `core.gate` |
| `strategy` | No | The swap strategy the plugin contributes to `core.swapStrategy` |
| `transport` | With `core.transport` | How the transport the plugin's desktop part contributes to `core.transport` secures its connections |
| `ui.placements` | With a UI bundle | Where the plugin's UI appears |

The schema requires `server` and `contracts.coreApi` whenever the manifest has
`methods`, `mcp`, `extensionPoints` or `contributes`, since those are served by
the server part (except a contribution to `core.transport`, which the desktop
part serves), `desktop` whenever it contributes `core.transport`,
`contracts.desktopApi` whenever it has `desktop`, `contributes` to hold
`core.gate` whenever it has `gates`, `core.swapStrategy` whenever it has
`strategy`, and `core.transport` whenever it has `transport`.

### Capabilities

Every plugin may call the base core API: `settings.*`, `jobs.*`, `clients.*`
and `points.*`. The other namespaces need a capability, so Settings can show what a
plugin uses before it is turned on, and a core without the feature refuses the
plugin instead of failing later. A call into a namespace the plugin did not
declare fails with error 3.

| Capability | Allows |
| --- | --- |
| `annotations` | `annotations.*` |
| `secrets` | `secrets.*` |
| `stats` | `stats.*` |
| `compose` | `compose.*`: the primitives a swap strategy acts on a stack's containers with |
| `stacks` | `stacks.*`: checking out, building and starting a stack, and its images, as the user can |
| `forwardCalls` | `forward.*`: calls and events for users who reach the server through the plugin, as the web plugin's. The user grants it by enabling the plugin. |
| `events` | `events.watch`: the core broadcasts the plugin names, such as `overlay.created` |
| `tools` | The methods behind the core's MCP tools ([Tools](core-api.md#tools)): whatever an agent can do |
| `logReader` | Resolve a stack’s Compose project and read timestamped records from [log sources](core-api.md#log-sources). Producers do not need it. |
| `agentCalls` | `tools.call` and the rest of "Serving agents": calls made as the agents the plugin serves. The user grants it by enabling the plugin. |

### Dependencies

First install brings in and enables required dependencies on the server,
including those of desktop parts. A dependent waits for these plugins to run.
It pauses if one stops and resumes when all return, unless explicitly disabled.
Optional dependencies add features when available. A plugin may call methods of, contribute
to points of, and fill slots of only the plugins it lists. Required
dependencies may not form a cycle across the installed plugins. An optional
dependency may name a plugin that is not installed, or does not exist yet.

An entry with `version` accepts only versions of that plugin in its semver
range, such as `{ "id": "agents", "version": "^0.2.0" }`. A required
dependency installed at a version outside its range keeps the plugin from
being enabled or started, and the Plugins page says why. An optional one
outside its range leaves the features that need it off.

### Features

A feature names a part of the plugin that works only while other plugins
run, so the app and agents see it only then. Each has an `id` (camelCase,
such as `agentAssist`), a `label` and optional `description` for the Plugins
page, and `plugins`: the plugins it needs, each a plugin ID or
`{id, version}`, every one of them in `dependencies`.

A feature is available while every plugin it needs is installed, enabled and
running, at a version in each range its feature entry and its dependency
entry give. An MCP tool, a UI placement or a settings property that belongs
to a feature names it in its own `feature`; it is offered only while the
feature is available, and comes back without a restart when it is. The
example above has two: `handoffs`, which needs the Handoff plugin, and
`agentLink`, which needs the MCP plugin.

Methods are always routed. A method whose feature is off returns error 5,
unavailable ([Errors](protocol.md#errors)); the plugin reads its features with
`plugins.features` and is sent `plugin.features` when availability or a missing dependency changes
([Plugins](core-api.md#plugins)).

### Desktop part

The desktop app has its own plugin store and [API](desktop-api.md). It
[starts enabled desktop parts](protocol.md#desktop-parts) before connecting
to a server and keeps them running in menu-bar mode. A plugin with both
parts lists both commands. One archive holds both programs and each host
runs only its own.

`desktop.methods` lists the desktop part's methods, in the shape of `methods`
(`readOnly` means nothing on this computer). The plugin's UI calls them with
the UI SDK's `call`, and the app sends them to the desktop part on this
computer (see [UI routing](desktop-api.md#the-plugins-ui)). The CLI and agents cannot reach them. A method name may appear in only one of
`methods` and `desktop.methods`. A desktop part requires
`contracts.desktopApi`.

### Methods

Each entry names a method (`<id>.<Method>`, PascalCase after the dot), with an
optional `description`, `readOnly`, `params` (each a name and a JSON Schema, in
call order) and `result` (a JSON Schema). The core routes only listed methods, and
the CLI uses `params` to list a stopped plugin's methods and to read its
arguments: a parameter whose schema has `"type": "string"` takes the argument
as text, any other as JSON, the same rule as for the server's own methods.

For a method returning a `pluginsdk.Job` directly, declare
`"result": {"type": "object", "format": "job"}`. The CLI follows that job
and exits with its outcome unless given `--no-wait`. Objects containing
a job alongside other data are returned as ordinary JSON.

`readOnly: true` says the method changes nothing and is safe for any signed-in
user to see. The core treats it as it does its own reads: a web user in the
viewer role may call it, and the call is left out of the audit log. Leave it
out for a method that changes something, or that returns something sensitive
such as a credential, a sign-in code or configuration: a method without it may
be called only by operators (for `deploy.*`) and admins, and every call is
audited.

Set `excludeFromDashboard: true` on a read method that returns information
a dashboard-only visitor must never receive. For instance, a card can expose
aggregate counts while a separate method reads individual log records. The
server enforces this distinction for every role in dashboard-only mode.

### Settings

`settings` is a JSON Schema with `"type": "object"`. The core validates the
settings against it and fills in each property's `default`.

- A property with `"writeOnly": true` is a secret. The core stores it in the
  keychain, never in the settings file, sends it only to the plugin's own
  stream, and never returns it to apps.
- The plugin's card on the Plugins page shows a generic settings form, folded
  away under Settings, for top-level properties of type `string` (`enum` as a
  select, `writeOnly` as a password field), `number`, `integer`, `boolean` (a
  switch) and `array` with `"items": {"type": "string"}` (a list of chips),
  using `title` as the label and `description` as the hint. Other properties
  are kept but left to the plugin's own panel: a `settings.section` placement
  with `"category": "plugin"` replaces the form in the card.
- `target` limits a field to the `server` or `client` installation. Only that
  installation reads its secret, applies its default or requires the field.
  Omit `target` to store a separate value on each installation.
- These annotations control the form and have no effect on validation.
  - `group`: a heading the field is listed under. Groups keep the order each
    first appears in; fields without one come first.
  - `when`: the name of a boolean property; the field shows only while it is
    on, as for placements.
  - `feature`: the plugin's feature the field belongs to; while it is off the
    form shows the field's label with what it needs, such as "Needs Agents",
    in place of the field.
  - `restart`: `plugin` when a change applies only once the plugin restarts,
    such as a port it listens on, or `app` when it applies only once the app
    reloads plugins' UI, such as a setting a placement's `when` names. After
    such a change to an enabled plugin, the app offers to restart it.

### Annotations

A map from annotation key (`<id>.<name>`) to the JSON Schema its values must
match. A plugin can set only keys it declares here. In this version
annotations attach to overlays only.

### MCP tools

| Field | Meaning |
| --- | --- |
| `name` | `<id>.<tool>`, lowercase with underscores after the dot, such as `t3.link_thread` |
| `description` | Shown to the agent and in agent settings |
| `input` | A JSON Schema with `"type": "object"` for the tool's arguments |
| `badge` | `read` (no badge), `reversible` ("Changes state") or `interrupting` ("Interrupts your work"), the tiers core tools use |
| `askFirst` | The default for the tool's "Ask first" switch. Missing means the same as core tools: on for `interrupting`, off otherwise. The user's own choice, saved by tool name, always wins. |
| `feature` | The plugin's feature the tool belongs to: agents see it only while the feature is available |

A call reaches the plugin as described in [Calls and routing](protocol.md#calls-and-routing).

### Extension points

`extensionPoints` lists points the plugin owns: `name` (`<id>.<point>`),
`kind` (`additive`: every contributor takes part; `exclusive`: the user picks
one, and with none picked the owner handles the call itself), `version` (the
point's own contract version) and `description`. Each point has its own spec,
written by its owner, that defines its calls.

`contributes` lists points the plugin fills, each with a version range for the
point's contract. The point's owner must be in `dependencies`, unless it is
the core (`core.*`). A contributor serves the point's calls as methods named
`<point>.<Call>`, which it does not list in `methods`. The server's core owns
`core.gate`, `core.swapStrategy` and [`core.logSource`](core-api.md#log-sources), filled by server parts; the desktop app
owns `core.transport`, filled by desktop parts.

### Gates

Each entry is one gate, which the core calls at a point of an operation on a
stack ([Gates](core-api.md#gates)). A plugin has at most one gate per point.

| Field | Meaning |
| --- | --- |
| `point` | `stack.beforeUp`, `stack.afterUp`, `overlay.beforeActivate`, `overlay.afterActivate`, `swap.started`, `swap.healthy`, `swap.beforeSwitch`, `swap.afterSwitch` or `swap.stopped` |
| `timeout` | Seconds the gate may take before it counts as refusing; default 600 |
| `before` | Plugin IDs whose gates at this point run after this one |
| `after` | Plugin IDs whose gates at this point run before this one |

### Strategy

The swap strategy the plugin contributes to the core's exclusive point
`core.swapStrategy` ([Swap strategies](core-api.md#swap-strategies)).

| Field | Meaning |
| --- | --- |
| `name` | Shown in the picker, such as "Blue-green" |
| `requires.healthcheck` | `true` when a service needs a health check in its Compose configuration |
| `requires.label` | A label the service must set, such as a proxy's `traefik.enable` |

The core offers the strategy only for services that have what `requires`
lists. These two are all this version checks; a plugin that contributes
`core.swapStrategy` without `strategy` is offered by its own name, for any
service.

### Transport

What the transport the plugin contributes to the app's `core.transport`
([Transports](desktop-api.md#transports)) says about the connections it makes, each in
a few words the app can show. The app refuses a transport to another computer
that leaves either out.

| Field | Meaning |
| --- | --- |
| `encryption` | How the connection is encrypted, such as "SSH" |
| `authentication` | How each end proves who it is, such as "SSH keys or passwords, and the host's key" |

### UI placements

Each placement puts one component of the plugin's UI bundle into a slot.
The [UI SDK](ui-sdk.md#slots) lists the slots and the props each passes.

| Field | Meaning |
| --- | --- |
| `id` | Unique within the plugin |
| `slot` | A slot from the [UI SDK](ui-sdk.md#slots), or a plugin-defined slot `<owner>.<name>`, whose owner must be in `dependencies` |
| `component` | The name of the bundle entry that default-exports the component, served at `/plugins/<id>/<version>/<component>.js`. Not used by `settings.category`, `service.logs` or `nav.item`, which have no component. |
| `label` | Shown on buttons, menu items, placeholders and inline errors |
| `description` | Shown under the label where the slot has room, such as a setup step |
| `order` | Lower comes first; default 100 (see the [UI SDK](ui-sdk.md#slots) for where the app's own items fall) |
| `display` | `inline` (default) or `menu` (the ⋯ menu); only for `*.actions` slots |
| `columns` | `dashboard.card` only: 1 (default) or 2, the grid columns the card spans |
| `when` | The name of a boolean setting of the plugin: the placement is drawn only while it is on (read when the app connects) |
| `hosts` | Where it appears: `desktop`, `web` or both (default) |
| `requires` | Host capabilities it needs (`editor`, `terminal`, `keychain`, `transports`, `nativeMenus`); hidden where one is missing |
| `feature` | The plugin's feature the placement belongs to: drawn only while the feature is available, and redrawn as it turns on or off |
| `method` | `overlay.source` only: a method of the plugin (`<id>.<Method>`) the source calls. The dialogs offer the source only to users whose role may call it, as `can` reports |
| `category` | `settings.section` only: an app category (`appearance`, `workspace`, `editor`, `handoffs`, `agents`), `plugin` for the plugin's own card on the Plugins page, where it replaces the generic settings form, or the `id` of one of the plugin's own `settings.category` placements |
| `page` | `nav.item` and `service.logs` only: the `id` of the plugin's `page` placement it opens |
| `icon` | `nav.item` and `settings.category` only: the icon drawn beside the label, one of the [Lucide](https://lucide.dev/icons/) icon names listed under `icon` in `manifest.schema.json` (such as `rocket`, `layout-dashboard` or `git-branch`). Default and fallback: `puzzle`. The list is fixed, so the app ships only those icons; a name outside it fails the schema. |
| `accent` | `nav.item` and `settings.category` only: the app palette colour of the tab, one of `sun` (default for a `nav.item`), `teal`, `pink`, `purple` (default for a `settings.category`) or `orange`. The app's own tabs use them: Checks teal, Overlays pink, Repos and Settings purple, Jobs orange, Stack sun. |

A plugin with `ui` ships its built bundle in `ui/` in its archive.

## Rules outside the schema

The manifest package checks these after the schema:

- Every method, MCP tool, annotation key and extension point name starts with
  the plugin's `id` and a dot.
- Method and tool names are unique within the plugin, across both parts'
  methods, as are placement `id`s.
- The owner of each `contributes` point and plugin-defined slot is in
  `dependencies`, except for the core's own points (`core.*`).
- A `nav.item` or `service.logs` placement’s `page` names a `page` placement, and a `settings.section`
  category that is not an app category or `plugin` names a `settings.category`
  placement. A `settings.category` placement's `id` is neither an app category
  nor `plugin`.
- No two `gates` have the same `point`.
- Each contract range, and each dependency's and feature plugin's `version`,
  parses as a semver constraint.
- Feature `id`s are unique, every plugin a feature needs is in
  `dependencies`, and every `feature` a tool, placement or settings property
  names is declared in `features`.
- Required dependencies form no cycle across all installed manifests.
