# Stack Orchestrator

Run a Docker Compose stack from branches across several Git repositories. Switch
what’s running at your usual development URL while leaving your working copies
and uncommitted changes in place.

Say a teammate wants you to review a gift card feature. It needs one branch in
the storefront, another in the orders API and a third in payments. Save those
branches together as an **overlay**, or import one your teammate shared.
Stack Orchestrator checks them out in separate Git worktrees and rebuilds the
affected services. When you’re done, choose **Use main checkouts** to switch back.

![The Marketplace stack running six services. The gift-cards overlay supplies three branches, and the API, storefront and worker carry its badge.](docs/images/stack.png)

## Install

[Download the latest release](https://github.com/literallyJoel/stack-orchestrator/releases/latest).
Choose a **client** for your computer. It includes the local server. You’ll
need Git, a running Docker engine and Docker Compose (`docker compose`) on the
machine that runs the stack.

- **macOS** · Open the universal `.dmg` and drag **Stack Orchestrator** into
  **Applications**, or unzip the universal client there. It runs on Apple
  silicon and Intel. The app is ad-hoc signed and isn’t notarised, so macOS
  may ask you to [approve it on first launch](https://support.apple.com/en-gb/guide/mac-help/mh40616/mac).
- **Linux** · Install GTK 4 and WebKitGTK 6.0 (`libgtk-4-1` and
  `libwebkitgtk-6.0-4` on Ubuntu 24.04). Extract the `client-linux` archive
  for your CPU (`amd64` for x86-64, `arm64` for AArch64). On Ubuntu 24.04
  follow the steps below. Otherwise run `./stack-orchestrator/stack-orchestrator`.

If a release has no client for your platform, [build from source](docs/development.md#build-the-desktop-app).
For a stack on another machine, [connect over SSH](docs/servers.md#connect-over-ssh).

### Ubuntu 24.04

WebKit needs a user namespace to sandbox the desktop window. If you see
`bwrap: setting up uid map: Permission denied`, the included AppArmor profile
allows this for the executable installed at the path below. Run these commands
from the extracted `stack-orchestrator` folder.

```sh
sudo install -Dm755 stack-orchestrator /opt/stack-orchestrator/stack-orchestrator
sudo install -m644 stack-orchestrator.apparmor /etc/apparmor.d/stack-orchestrator
sudo apparmor_parser -r /etc/apparmor.d/stack-orchestrator
/opt/stack-orchestrator/stack-orchestrator
```

Only the installation needs administrator privileges. To update this
system-wide copy, repeat the install steps from the new archive.

## Run your first stack

1. Choose the **workspace folder** that contains your repositories. For
   `~/work/storefront` and `~/work/orders-api`, choose `~/work`.
2. Name the stack and select your Compose files in the order you normally
   use them. Keep the same Compose project name to reuse your existing volumes.
3. Under **Service repos and tags**, check which repositories each service
   builds from or mounts. These mappings tell an overlay what to switch.
4. Choose **Save stack**, then **Start**. Open **Jobs** for build output or
   select a service and choose **View logs**.

Try **Running from → New temporary overlay…** to test a branch once.
Use **Overlays → New overlay** for a combination you want to keep or share.
[See how switching and sharing work](docs/overlays.md).

## Keep an eye on the stack

The optional **Web access** plugin adds a dashboard with service health,
resource use and history. Choose **Compact** for a denser view, or **Display
mode** for a spare monitor. [Set up the dashboard](docs/servers.md#dashboard-and-browser-access).

![The compact dashboard in dark mode showing host usage, three stacks, container health and one hour of history for Marketplace.](docs/images/dashboard.png)

For searchable history, install the optional [Logs plugin](plugins/logs/README.md).
Follow several services live, filter by a request ID or jump to the logs
around a restart. Use an existing VictoriaLogs instance or have the plugin
run VictoriaLogs and Vector with Docker.

## Guides

Reading this in a Linux download? [Open the README with screenshots and guides on GitHub](https://github.com/literallyJoel/stack-orchestrator#readme).

- [Overlays and team reviews](docs/overlays.md) covers sharing, parking work and returning to your own branches.
- [Servers and plugins](docs/servers.md) covers remote workspaces, browser access and updates.
- [Automation](docs/automation.md) covers checks, Compose hooks, agents, deployments and the CLI.
- [Development](docs/development.md) and [writing plugins](docs/plugins/README.md) cover building, testing and extending the app.
