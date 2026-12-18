# Plugin protocol

Version: 0.1.0

[Plugin development guide](README.md)

Deprecation: a deprecated method, argument, event, field or prop keeps working
for at least one minor release after the one that deprecates it, and logs a
warning each time it is used. See "Versions" for how minor releases are counted.

The server starts, communicates with and stops a plugin's server part.
The desktop app follows the same protocol with its own folder as
`<appDir>` (see [Desktop parts](#desktop-parts)). The protocol covers the
[manifest](manifest.md). The [core API](core-api.md) defines the methods
a server part can call.

## Versions

Every plugin contract (this protocol, the core API, the UI SDK and the desktop
API) has a semver version. Plugins state a range for each one they use, as a
`github.com/Masterminds/semver/v3` constraint, normally a caret range such as
`^0.1.0`.

- From 1.0.0, a breaking change bumps the major version, an addition the minor.
- Before 1.0.0 the minor version takes the major's place: a breaking change
  goes from 0.1 to 0.2, and an addition from 0.1.0 to 0.1.1. A caret range
  reads the same way, so `^0.1.0` means `>=0.1.0 <0.2.0`.
- Deprecation follows the rule at the top of each spec, counting minor
  releases the same way.

The per-build contract fingerprint in the app's `Hello` is a separate check and
does not change.

## Transport

Messages are JSON-RPC 2.0, one JSON object per line, as in `internal/rpc`
(`wire.go`). Each plugin has one stream: its own Unix socket, on every platform
including Windows 10 and later. The same stream carries calls in both
directions, replies and events.

- A message with `method` and `id` is a request from the other side. A
  message with `id` and no `method` is a reply to one of your own requests.
  Each side numbers its own requests from 1, so the two sides' IDs never need
  to differ.
- A message with `method` and no `id` is a notification. Unknown notifications
  are ignored.
- Requests may run at once and their replies may come in any order.
- `$/cancelRequest` with params `{"id": <request id>}` cancels a request the
  sender made. The receiver stops the work if it can and still replies.
- Methods named `$/…` belong to this protocol. Every other request carries its
  arguments as a JSON array (positional, like `rpc.Server`), or no params when
  there are none.

## Starting

1. The core creates `<appDir>/run/plugins/` (mode 0700) and listens on
   `<id>.sock` in it (mode 0600).
2. It starts the manifest's `server.command` with the plugin's folder as the
   working directory, `STACK_ORCHESTRATOR_PLUGIN_SOCKET` set to the socket's
   path and `STACK_ORCHESTRATOR_PLUGIN_DATA` set to the plugin's data folder,
   `<appDir>/plugin-data/<id>` (mode 0700, created if missing). The data folder
   is the plugin's to keep files in: it survives updates and rollbacks and is
   deleted only when the plugin is removed. It writes a launch token, 64
   lowercase hex characters (32 random bytes) and a newline, to the process's
   stdin, then closes stdin.
3. The plugin connects to the socket and, within 10 seconds of starting, sends
   the handshake.
4. The core accepts one connection. It closes it without a reply unless the
   token matches and, on Linux and macOS, the connecting process is the one it
   started (`SO_PEERCRED`, `LOCAL_PEERPID`). Windows has no peer check and
   relies on the token.

### Handshake

The plugin's first message is a request:

```json
{"jsonrpc": "2.0", "id": 1, "method": "$/handshake",
 "params": {"token": "<64 hex>", "id": "t3", "version": "0.1.0", "protocol": "0.1.0"}}
```

| Field | Meaning |
| --- | --- |
| `token` | The launch token from stdin |
| `id`, `version` | Must equal the manifest's `id` and `version` |
| `protocol` | The protocol version the plugin was built against |

The contract ranges and capabilities come from the manifest, which the core has
already checked before starting the plugin. The handshake checks that the
running program is the one the manifest describes and speaks a protocol the
core supports.

The core replies with what it provides:

```json
{"jsonrpc": "2.0", "id": 1,
 "result": {"protocol": "0.1.0", "coreApi": "0.1.0", "settings": {"baseUrl": "http://127.0.0.1:3773"}}}
```

The server's reply names the core API it offers as `coreApi`, and the desktop
app's names the desktop API as `desktopApi` instead. Each leaves out the other.
`settings` is the plugin's settings (see Settings). If the core's protocol
does not satisfy `^` the plugin's `protocol`, or the
`id` or `version` differ from the manifest, the core replies with error code 4
(incompatible), closes the stream, and marks the plugin `incompatible` with
that message.

### Desktop parts

The desktop app starts the `desktop.command` of each plugin enabled in its own
store, as above, with `<appDir>` the app's `client` folder (for example
`~/.config/StackOrchestrator/client`), apart from a server on the same
computer. It starts them before it connects to a server, keeps them running
while only its menu-bar item is shown, and stops them when it quits. Desktop
parts have the same lifecycle, logs, settings and events as server parts;
their events go to the app's own UI. The app checks the manifest's
`desktopApi` range against the [desktop API](desktop-api.md) version, just
as the server checks `coreApi`. The app sends a desktop
part the methods its manifest lists under `desktop.methods`, called by the
plugin's UI.

## Lifecycle

| State | Meaning |
| --- | --- |
| `starting` | Started, not yet ready |
| `running` | Ready; its methods, tools and contributions are live |
| `crashed` | Exited, lost its stream or failed a health check without being asked to stop; restarting |
| `stopped` | Disabled, or stopped for an update or shutdown |
| `incompatible` | Refused at the manifest check or the handshake; not restarted |

The core broadcasts `plugin.state` to apps on every change.

- **Ready.** After the handshake the plugin does any setup it needs, which may
  call the core API, then sends the notification `$/ready` (no params). It
  becomes `running`. A plugin that is not ready 30 seconds after starting is
  stopped and treated as crashed.
- **Health.** Once the plugin is running, the core sends the request
  `$/health` (no params) every 30 seconds; the plugin replies with a `null` result. No reply within 10 seconds
  counts as a crash.
- **Stop.** The core sends the request `$/stop` (no params). The plugin finishes
  or cancels its work, replies with a `null` result and exits. The core kills a
  plugin that has not exited 10 seconds after the request. A plugin whose stream
  closes must exit.
- **Crash.** The core restarts a crashed plugin with backoff: 1 second,
  doubling to 60 seconds, back to 1 second after 5 minutes running.

While a plugin is not `running`, its methods, MCP tools and contributions fail
with error code 2.

## Logs

A plugin logs by writing lines to stdout or stderr. The core writes each line to
the server log with a `plugin` attribute and keeps the last 1,000 lines per
plugin for the Plugins page.

A line that is a JSON object with `level` and `msg` fields, which is what
`log/slog`'s `JSONHandler` writes, keeps its level, message and other fields.
Any other line is logged at INFO from stdout and WARN from stderr.

## Settings

The core stores each plugin's settings, validated against the manifest's
`settings` schema, with the schema's `default` values filled in for missing
properties. A plugin receives them in the handshake reply, and again as the
event `settings.changed` whenever they change. Both go only to that plugin's
stream, so fields marked `writeOnly` (secrets) are included. See
[`settings.set`](core-api.md#settings).

## Events

An event is the notification `event` with params
`{"name": "<name>", "data": <any JSON>}`, the same message the server already
sends to apps.

- **Broadcast from a plugin.** The name must start with the plugin's ID and a dot
  (`t3.signin`). The core broadcasts it to every connected app. An event with
  an unrecognised prefix is dropped and logged. Plugins do not receive
  each other's events in this version.
- **Warning to the host.** The reserved event `$/warning` carries a plain
  string in `data`. The host shows the sending plugin as **Limited** in
  Settings while its state stays `running`. Calls and dependencies remain
  available. Use `p.SetWarning(message)` in Go and `p.SetWarning("")` on
  recovery. The warning expires when that process stops. Clients can see it,
  so keep secrets and raw errors out of the message.
- **To a plugin.** The core sends a plugin only the core API events addressed
  to it (`settings.changed`, `jobs.cancel`, `stats.sample`; see [Events to plugins](core-api.md#events-to-plugins)).

## Calls and routing

Every call goes through the core:

| From | Method | Delivered to |
| --- | --- | --- |
| A plugin | A core API method, such as `annotations.set` | The core |
| A plugin | `<other id>.<Method>` | That plugin, only if the caller's manifest lists it in `dependencies`; otherwise error 3 |
| An app or the CLI | `<id>.<Method>` listed in the plugin's manifest `methods` | That plugin, with the same method name and arguments; an unlisted name fails with -32601 without reaching the plugin |
| The MCP server | An MCP tool declared in `mcp.tools` | That plugin, as a request whose method is the tool's name (`t3.link_thread`) and whose params are `[<the tool's input object>]` |
| The owner of an extension point | A call the point defines | Each chosen contributor, as a request named `<point>.<Call>`, such as `handoff.provider.Status`; the point's own spec defines the calls |

The core forwards the result or error unchanged. When the original caller
cancels or disconnects, the core sends `$/cancelRequest` for the forwarded
request.

Plugin method names are `<id>.<Method>`, with `Method` in PascalCase like the
server's own methods (`t3.Status`). Core API names are `<namespace>.<method>`
in camelCase (`jobs.start`). Plugin IDs may not be core API namespaces, so the
two never clash.

## Errors

Errors use JSON-RPC's `error` object: `code`, `message`, and for some codes
`data`.

| Code | Meaning | `data` |
| --- | --- | --- |
| -32700, -32600, -32601, -32602, -32603 | JSON-RPC's own: parse error, invalid request, no such method, invalid arguments, internal error | — |
| 1 | The method failed; `message` is its error, shown to the user as is | — |
| 2 | Plugin not running | `{"plugin": "<id>", "state": "<state>"}` |
| 3 | Not allowed: an undeclared dependency or capability, or another plugin's annotation key | — |
| 4 | Incompatible: refused at the handshake | — |
| 5 | Unavailable: the method belongs to a feature that is off, because a plugin it needs is not available ([Features](manifest.md#features)). The plugin returns it; `message` says what is missing. | `{"plugin": "<id>"}`, the plugin it needs |

The JSON-RPC codes and code 1 are the ones `internal/rpc` already uses. Codes 2
to 5, and the optional `data` member, are new with this protocol.
