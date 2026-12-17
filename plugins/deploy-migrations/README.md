# Deploy migrations

[Install Deploy migrations](../../docs/servers.md#add-a-plugin)
(`deploy-migrations`) on the server with [Deploy](../../docs/automation.md#deployments).
It runs one migration command for the selected service during a Blue-green swap.

1. Choose **Blue-green** for that service under **Settings → Workspace → Strategies**.
2. On the stack, choose **Migrations** and select the same service.
3. Enter the program and each argument on its own line, then choose **Save**.
   For example, this runs a Laravel migration.

   ```text
   php
   artisan
   migrate
   --force
   ```

The command runs directly. Blank lines are ignored, and embedded spaces
and quotes stay in the argument. Use **Clear** to remove the migration.

Migrations and deployment history belong to the selected workspace. Older
versions stored them by stack ID alone. When upgrading, select the workspace
they belong to so that its stacks keep those settings.

## What happens on rollout

The [gate](../../docs/plugins/core-api.md#gates) runs at `swap.beforeSwitch`,
after the image is built and before new containers start. It runs the command
in a disposable container using the new image. Check the rollout job for output.
A non-zero exit stops the swap and the old containers keep serving.
Recreate and starts with no running container skip the gate.

**Keep the schema compatible with the old version.** For example, deploy
code that stops reading a column before dropping it in a later rollout.
Image rollback does not reverse database changes. During a Blue-green
rollback the same command runs in the restored image, so make sure the
command is safe to repeat and works with both versions.
