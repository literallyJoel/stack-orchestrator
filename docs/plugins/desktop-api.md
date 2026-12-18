# Desktop API

Version: 0.1.0

[Plugin development guide](README.md)

Deprecation: a deprecated method, argument, event, field or prop keeps working
for at least one minor release after the one that deprecates it, and logs a
warning each time it is used.

The desktop API gives plugins access to prompts, keychain storage, links,
local apps and terminals, notifications, menu-bar items and settings. It
also defines the [calls a transport answers](#transports). See the
[versioning rules](protocol.md#versions) and the
[recorded signatures](../../internal/desktopapi/testdata/desktop-api.golden).

The app starts [desktop parts](protocol.md#desktop-parts) on the user's
computer before connecting to a server. They stay running in menu-bar mode.
The app checks the [manifest's desktopApi range](manifest.md#desktop-part)
before launch and reports its version during the handshake. A desktop part
can reach only its own server part, through `server.call`.

## Conventions

- Methods are `<namespace>.<method>` and take their arguments as a JSON array,
  in the order listed. A `?` marks a result that may be `null`.
- Types are written as TypeScript, describing the JSON.
- Error codes are the protocol's ([Errors](protocol.md#errors)). A method that fails
  for its own reasons returns code 1 with a message fit to show the user.
- Every desktop part may call every method; there are no capabilities.
- Each call acts for the plugin whose stream it arrives on, as core API calls
  do ([Caller](core-api.md#caller)). A plugin cannot act as another.

## Keeping secrets on this computer

What a desktop part asks the user and keeps in its keychain is for that plugin
alone:

- A prompt's answer, a keychain value and the plugin's settings, secrets
  included, go only to that plugin's own stream. They are never broadcast to
  the app's UI or any other plugin, and never sent to a server.
- The app keeps answers as secrets until they are sent: they are redacted from
  its logs and errors.
- A plugin's keychain on this computer is apart from its secrets on any
  server, even a server on the same computer: the app keeps them under the
  keychain service `stack-orchestrator.desktop.<id>`, and servers under
  `stack-orchestrator.plugin.<id>`.

## Types

```ts
type Prompt = {
  kind: "text" | "secret" | "confirm" | "hostKey";
  title: string; // short: the dialog's title and the answer's label
  message: string; // the question, shown as written, line breaks kept
};

type Notification = {
  id: string; // the plugin's own; another with the same id replaces it
  title: string;
  body: string;
  actions: { id: string; title: string }[]; // buttons, in order
};

type MenuItem = {
  id: string; // "" for a greyed-out status line that can't be clicked
  label: string;
};
```

## Methods

### Prompts

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `prompt.ask` | `prompt: Prompt` | `string?` | 1 for an unknown `kind` |

Shows the prompt in the app's window, bringing the window forward, and waits
for the user. The result is `null` when the user cancels.

| Kind | The user sees | Result |
| --- | --- | --- |
| `text` | A text field | The text |
| `secret` | A password field | The text |
| `confirm` | Approve and Cancel | `"yes"` |
| `hostKey` | The message, a reminder to check the fingerprint, and Trust host and Cancel | `"yes"` |

Prompts from the app and every plugin wait in one queue and show one at a
time, oldest first, each naming the plugin that asked. Cancelling the request
(`$/cancelRequest`) or stopping the plugin withdraws its prompt. A prompt has
no time limit of its own.

### Keychain

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `keychain.get` | `name: string` | `string?` | 1 for a bad name |
| `keychain.set` | `name: string, value: string` | `null` | 1 for a bad name |
| `keychain.delete` | `name: string` | `null` | 1 for a bad name |

Secrets the plugin keeps on this computer, such as a token it made, in the
system's secret store (the login Keychain on macOS, the Secret Service
elsewhere). A name is 1 to 64 letters, digits, `-` and `_`. `get` returns
`null` for a name with no value. The plugin's `writeOnly` settings live in the
same keychain service under accounts these names cannot reach.

### Opening things

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `open.url` | `url: string` | `null` | 1 unless the URL is `http` or `https` |
| `open.deepLink` | `url: string` | `null` | 1 for `http`, `https`, `file` or no scheme |
| `open.terminal` | `argv: string[]` | `null` | 1 when `argv` is empty, or no terminal app is found |

- `open.url` opens a page in the user's browser.
- `open.deepLink` opens a link to another app, such as `vscode://…`, with the
  app the system has for its scheme.
- `open.terminal` opens a new terminal window on this computer that runs
  `argv`, each element passed as one argument, and stays open after it ends so
  its output can be read. A sign-in flow uses it for a command such as
  `ssh -t host …`.

### Notifications

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `notifications.send` | `notification: Notification` | `null` | 1 without an `id` or `title` |

Shows a native notification, with a button for each action. When the user
chooses one, the plugin that sent it, and only that plugin, receives
`notifications.action`; clicking the notification itself sends nothing.
Notifications appear on macOS and Linux, when the user allows them; elsewhere,
or when they are turned off, `send` succeeds and nothing is shown.

### Menu-bar items

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `menu.set` | `items: MenuItem[]` | `null` | — |

Replaces the plugin's items in the app's menu-bar menu, where they appear under
the plugin's name, after the app's own items. An empty list removes them, and
so does the plugin stopping. Clicking an item sends the plugin
`menu.clicked`. The menu-bar item exists on macOS only; elsewhere `set`
succeeds and the items are kept but not shown.

### The server

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `server.call` | `method: string, args: unknown[]` | `unknown` | 1 unless `method` is one of the calling plugin's own, `<id>.<Method>`; 1 when no server is connected |
| `server.build` | — | `ServerBuild` | — |

Calls a method of the plugin's server part on the server the app is connected
to, over the app's own connection, and returns its result. A desktop part uses
it to pass on what it receives on this computer, such as a request from an
agent here. It can reach no other plugin and no core method, so an error from
the server is the plugin's own. A call waits up to 15 seconds for a connection that
is starting.

`server.build` says which server this app was made for, so a transport can
install it on a host that has none (the app's own update does the same through
the transport's `Run`). It needs no connection.

```ts
type ServerBuild = {
  release: string; // the release to download, such as "1.4.0"; "" for a development build
  contract: string; // the fingerprint of the server API the app uses; a server with another is refused
  source: string; // the checkout a development build builds the server from; "" when it has none
};
```

### Settings

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `settings.get` | — | `object` | — |
| `settings.set` | `values: object` | `null` | 1 when `values` does not match the manifest's `settings` schema; the message names the field |

The plugin's settings on this computer, kept by the app apart from the same
plugin's settings on any server, and edited under This computer in Settings →
Plugins. `settings.get` returns them with defaults filled in and secrets as
their values; the handshake and `settings.changed` carry the same. `set`
behaves as the core API's `settings.set`: a `writeOnly` property left out of
`values` keeps its stored value, an empty string removes it, and the plugin
receives `settings.changed`.

## Events

Each goes only to the plugin it is about, on its own stream.

| Event | Data | When |
| --- | --- | --- |
| `settings.changed` | `object` | The plugin's settings changed ([Settings](protocol.md#settings)) |
| `notifications.action` | `{ id: string; action: string }` | The user chose `action` on the plugin's notification `id` |
| `menu.clicked` | `{ id: string }` | The user clicked the plugin's menu item `id` |

## The plugin's UI

A plugin's UI calls its desktop part's methods with the UI SDK's `call`, as it
calls its server part's: the app sends a call to this computer's desktop part
when the plugin is installed here and its manifest lists the method under
`desktop.methods`, and to the server otherwise ([The SDK](ui-sdk.md#the-sdk)). A
desktop part's events reach its UI as the server part's do.

## Transports

A transport is how the app reaches a server on another computer. The app owns
the extension point `core.transport` (version 0.1.0, exclusive), and a plugin's
desktop part fills it by listing it in `contributes` with its `transport`
section ([Transport](manifest.md#transport)). A transport's ID is its plugin's. The
app has one of its own, `local` for this computer, where it starts its own
server. The first-party `ssh` transport uses the system’s OpenSSH configuration.
The [`tailscale` transport](../servers.md#connect-over-tailscale-ssh) resolves a
saved device ID using the local Tailscale client and runs `tailscale ssh`.

### Saved servers

The app keeps each saved server as:

```ts
type Target = {
  id: string;
  transport: string; // "local", or the plugin ID of a transport, such as "ssh"
  label?: string; // shown in the server picker
  settings?: unknown; // the transport's own, such as an SSH host
};
```

Only the transport reads `settings`. The app passes them as the first argument
of every call, as it saved them, so a transport keeps no state per server. An
exclusive point otherwise has one pick per point; `core.transport` has one per
saved server, which is its `transport`. Like any pick, a transport that is
missing, disabled or doesn't fit the point's version is an error, never a
quiet fallback: the server stays saved, and the app says the plugin isn't
running.

### Security

A transport's `transport` section says, in a few words the app can show, how
it encrypts the connection (`encryption`) and how each end proves who it is
(`authentication`). The app refuses to connect through a transport to another
computer (`IsLocal` is `false`) unless it gives both.

### Calls

The app calls these as `core.transport.<Call>` on the saved server's
transport, as an owner calls a point's contributor ([Extension points](core-api.md#extension-points)). `settings` is the saved server's.

| Call | Arguments | Result |
| --- | --- | --- |
| `core.transport.Connect` | `settings, interactive: boolean` | `Connection` |
| `core.transport.Run` | `settings, command: string, stdin: string` | `RunResult` |
| `core.transport.TerminalCommand` | `settings, command: string` | `string[]` |
| `core.transport.EditorAddress` | `settings, editor: string` | `string?` |
| `core.transport.IsLocal` | `settings` | `boolean` |

```ts
type Connection = {
  command: string[]; // a program on this computer and its arguments
  env?: Record<string, string>; // added to the app's environment
  advice?: Advice[]; // explains what the command prints when no server answers
};

// The app adds `say` after what the command printed, as a sentence, when it
// contains `contains`; the first match counts.
type Advice = { contains: string; say: string };

type RunResult = { exitCode: number; stdout: string; stderr: string };
```

- `Connect` returns a command the app runs on this computer. The app speaks
  the protocol to it over its stdin and stdout, as it would to the server's
  `dial` command, and stops it when the connection ends. Lines it prints
  before the server's hello, such as a login shell's greeting, are skipped,
  and what it writes to stderr is shown, with the first `advice` it matches,
  when no server answers. With
  `interactive`, the user has just chosen the server, so the transport may ask
  them questions with `prompt.ask` before it answers; without, the app is
  reconnecting on its own and the transport should fail rather than ask. The
  app waits up to 3 minutes for an interactive connection and 30 seconds
  otherwise.
- `Run` runs a shell command line on the server's host, in a login shell, with
  `stdin` (base64, as JSON carries bytes) as its input, and returns how it
  ended. A command that fails is a result; an error means the host could not
  be reached. The app uses it to update the server.
- `TerminalCommand` returns the program and arguments that run a shell
  command line on the host from a terminal window on this computer, such as
  `["ssh", "-t", "--", "vps", command]`. The app uses it for sign-in flows.
- `EditorAddress` returns where the editor `editor` (`vscode` or `zed`) opens
  the host's folders, such as VS Code's `ssh-remote+vps` or Zed's
  `ssh://vps`. The app passes it to VS Code as `--remote <address> <path>` and
  to Zed as `<address><path>`. `null` means the editor can't open the host's
  folders, and the app turns Open in editor off.
- `IsLocal` says whether the host is this computer, so the app opens its
  folders and pickers here rather than on the server. The app also calls it
  when a server is saved, so a transport can refuse settings it can't use
  with an error that says why.

### Tunnelling through the plugin

A transport that carries the connection in its own process, such as a VPN
client, has no separate program to return. Its `Connect` returns its own
program (the path its desktop part runs from) with arguments that make it
relay stdin and stdout to the server, and the app runs that as it runs any
`Connect` command. The relay can reach the running desktop part, which holds
the tunnel, however the plugin likes, such as a socket in its data folder.
This version has no other way to stream a connection through a desktop
part.
