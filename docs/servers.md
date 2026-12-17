# Servers, plugins and updates

The desktop app starts a background server on **This computer**. That server
owns the workspace, Git operations, Compose and jobs. Quitting the app leaves
the server running. Reopening the app reconnects to it.

When you select another server, the folder picker, Git credentials, Docker
engine and commands all belong to that machine. Your desktop preferences
and connection plugins stay on your computer.

Open the server menu in the sidebar and choose **Manage Transports** to
install or enable connection plugins in **Settings → Plugins → Transports**.
With one enabled transport, the server menu opens its form directly. With
several, choose the transport from **Add server**.

## Connect over SSH

1. On the remote host, check that the account you’ll use can read the repos
   and run `git`, `docker info` and `docker compose version`.
2. Enable **SSH** in **Manage Transports**. During initial setup you can
   choose **This computer → Install SSH** before choosing a local workspace.
3. Choose **Add SSH server** or **Add server → SSH server**. Enter
   `user@host` or an alias from your SSH config, save it and choose **Connect**.
   Use an alias for a custom port or identity file.
4. If the server command is missing, edit the failed connection and choose
   **Install the server on this host**. The installer checks prerequisites,
   offers `~/.local/bin` and sets up a login service. Save the updated command
   and connect again. If you already installed the server, enter its absolute
   path under **Advanced → Server command**.

OpenSSH uses your existing config and agent. Choose **Reconnect** if SSH
needs a fresh prompt. The connection carries requests to a private Unix
socket. SSH access alone doesn’t require a web listener or an exposed app port.

### Install the server by hand

Choose the `stack-orchestrator-server-<os>-<arch>.tar.gz` archive from the
[same release as the client](https://github.com/literallyJoel/stack-orchestrator/releases).
Use `linux` or `darwin` and the **host’s** architecture. For example, on an
x86-64 Linux host, run these commands as the workspace user in the download
folder.

```sh
mkdir -p "$HOME/.local/bin"
tar -xzf stack-orchestrator-server-linux-amd64.tar.gz -C "$HOME/.local/bin"
"$HOME/.local/bin/stack-orchestrator-server" version
```

An SSH connection starts the server on demand. For continuous access, run
`stack-orchestrator-server install-service` to start at login through systemd
or launchd. Use `uninstall-service` to remove that registration. To diagnose a
startup problem, use `status` to check for an existing server and `serve` to
run one in the foreground.

## Connect over Tailscale SSH

Use this for desktop access to an existing [server](#install-the-server-by-hand).
The connection uses the Tailscale client on each machine. It works independently
of browser access and the plugins installed on the server.

1. Sign in to Tailscale on this computer. The [Tailscale CLI](https://tailscale.com/docs/reference/tailscale-cli)
   and OpenSSH must be available on your PATH.
2. Enable [Tailscale SSH](https://tailscale.com/docs/features/tailscale-ssh)
   on the remote machine. Its tailnet policy must allow you to reach port 22
   and sign in as the account running Stack Orchestrator.
3. Install and enable **Tailscale** in **Manage Transports**
   or choose **Install Tailscale** in the initial server picker.
4. Choose **Add Tailscale server** or **Add server → Tailscale server**.
   Select the device, enter the remote
   account name and save. Set **Advanced → Server executable path** if the
   remote shell can’t find the executable.
5. Choose **Connect** and complete any browser check. If a background
   connection or update needs verification, reconnect from the picker first.

The picker remembers the device ID. If you replace a machine, edit the saved
server and select its replacement even if you reused the hostname.

## Add a plugin

**Settings → Plugins** distinguishes plugins on the selected server from
those in the desktop app. The distinction matters even when both run on
your laptop. For example, **Web access** belongs on the server. **SSH**
belongs in the desktop app.

Open **Available to install** in the section for the destination. When
connected remotely, **On** followed by the server name is the remote
installation and **In this app** is your desktop. Choose **Install** next
to the plugin, then use its switch to enable it. If the app asks you to
restart, do so to load the new UI.

Installing a plugin can also install and enable its required dependencies
on the selected server. If a dependency goes offline, the plugin pauses
until it returns. This also applies to desktop plugins. For example, the
[local agent relay](automation.md#connect-agents) pauses when you select a
server without Agent tools.

### Install from the command line

On a headless server, run the following as the workspace user. This example
installs Web access. For the local server included in the desktop app, use
`stack-orchestrator server` in place of `stack-orchestrator-server`.

```sh
stack-orchestrator-server call PluginService.Offers
```

Find `web` in the result, then use its `version` in place of `X.Y.Z`.

```sh
stack-orchestrator-server call PluginService.Install web X.Y.Z
stack-orchestrator-server plugins enable web
```

If you already have a trusted plugin ZIP for that machine, use
`stack-orchestrator-server plugins install /absolute/path/to/plugin.zip`
instead of the catalogue install. This runs native code as your user.
A new plugin starts disabled.

Reconnect or restart the app to load a new plugin UI. Check
`stack-orchestrator-server plugins logs web` if it fails to start.

### Where credentials live

The host running a plugin stores its secrets. macOS uses the login Keychain.
Linux uses the Secret Service via `secret-tool` (`libsecret-tools` on Ubuntu).
If that service is unavailable, as on many headless servers, the fallback is
user-only files in `${XDG_CONFIG_HOME:-$HOME/.config}/StackOrchestrator/secrets`.

## Dashboard and browser access

After enabling **Web access** (`web`), open `http://127.0.0.1:7480/` on the
server. To add the same page to the desktop sidebar, turn on **Show the
dashboard on the desktop** in the plugin settings and restart the app.

- **Customise** lets you hide, resize and reorder cards. The layout and
  **Compact** preference are saved per server in that client.
- **Display mode** hides the app navigation. Bookmark `/?display=1` for a
  wall display. Press Escape to leave. **Dashboard only** is a separate
  access restriction for all browsers, including admins. Enable it from the
  desktop if you want to limit what a browser can read or change.
- **History** covers the selected time window, including gaps when the
  stack wasn’t active. A new server with five minutes of samples fills only
  the right edge of a one-hour chart.
- **Endpoints** checks published ports, Traefik host rules and URLs you add
  in stack settings. Probes run from the server while the active stack runs.

### Give others access

The default loopback listener treats local requests as `owner`, an admin.
**Anyone who can reach that listener as a local client has that access.**
Avoid forwarding it directly to other users.

For a reverse proxy, configure **Trusted proxies** with the proxy’s source
address, including `127.0.0.1` for a local proxy. Have the proxy authenticate
users, replace any incoming user header with the verified username
(default `X-Forwarded-User`), and forward WebSocket upgrades for `/rpc`.
Once loopback is trusted as a proxy, direct requests without the header
are rejected. Use this setup only on a host where local clients are trusted.

For HTTPS on a tailnet, enable **Web access** and **Tailscale** on the
**server**. Enable MagicDNS and HTTPS in your tailnet. In the Tailscale
plugin’s settings, choose a hostname, enter an auth key and restart the
plugin. Approve the new device if your tailnet requires it. This service
has its own device identity. Once it has joined, you can clear the key.

Open the service’s full HTTPS address from a device on your tailnet. Under
**Web access → Access**, use each person’s Tailscale login. Tagged devices
have no individual login. Requests from the tailnet use a private socket,
so leave **Trusted proxies** alone unless you also run a reverse proxy.

Assign usernames under **Access**. Unlisted users are denied. **View logs**
shows viewers the latest 300 lines. Operators and admins can follow live
output and stop it in **Jobs**. Operators can also change stacks, overlays,
jobs and deployments, and admins manage configuration.
For a shared screen, **Dashboard only** excludes
logs and hides private pull request details unless you explicitly opt in.

## Updates

**Settings → Updates** lists app and plugin updates separately. Check both
the server and desktop sections if a plugin still shows an older UI. Review
the release notes, apply the plugin update and follow the restart prompt.
Updating the app or remote server leaves independently versioned plugins in place.

The local server updates with the app after running jobs finish. For a remote
server, a mismatch in the API blocks workspace access. A compatible version
difference can be dismissed. Choose **Update server** or **Update this app**
to match the newer release. Let running jobs finish first. If the server
can’t download or verify an update, the dialog shows the failed step.

For a standalone release build, `stack-orchestrator-server update --check`
reports the available release. `update` installs it and `update --version X.Y.Z`
selects a specific version. Development builds use a [matching source build](development.md#build-the-server)
instead. The built-in catalogue and release downloads require assets that
GitHub serves without signing in.
