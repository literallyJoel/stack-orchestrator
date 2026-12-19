import { useState } from "react";
import { call, can, openDialog, Select, toast } from "@stack-orchestrator/ui-sdk";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";
import { Button } from "/sdk/bandstand/button.js";
import { Label } from "/sdk/bandstand/label.js";
import { Textarea } from "/sdk/bandstand/textarea.js";
import { joinCommand, splitCommand } from "./command.js";
import "./style.css";

function MigrationForm({ stack, close }) {
  const { data, error, loading, reload } = useCall("deploy-migrations.Get", stack);
  if (loading) return <p className="text-sm text-muted-foreground">Loading…</p>;
  if (error) {
    return (
      <div className="flex items-center justify-between gap-2">
        <p role="alert" className="text-sm text-destructive">{error}</p>
        <Button variant="outline" onClick={reload}>Retry</Button>
      </div>
    );
  }
  return <MigrationFields stack={stack} state={data} close={close} />;
}

function MigrationFields({ stack, state, close }) {
  const [service, setService] = useState(state.migration?.service ?? state.services[0] ?? "");
  const [command, setCommand] = useState(() => joinCommand(state.migration?.command ?? []));
  const [error, setError] = useState("");
  const [pending, setPending] = useState(null);

  const apply = async (action) => {
    if (pending) return;
    setPending(action);
    setError("");
    try {
      if (action === "clear") {
        await call("deploy-migrations.Clear", stack);
        close("Cleared");
      } else {
        await call("deploy-migrations.Set", stack, service, splitCommand(command));
        close("Saved");
      }
    } catch (err) {
      setError(err.message);
      setPending(null);
    }
  };

  const available = state.services.includes(service);
  return (
    <form className="flex flex-col gap-3" onSubmit={(e) => { e.preventDefault(); void apply("save"); }}>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="migration-service">Service</Label>
        <Select
          id="migration-service"
          disabled={!!pending}
          title={service}
          aria-describedby={available ? undefined : "migration-unavailable"}
          value={service}
          onChange={setService}
        >
          {!available && <option disabled value={service}>{service || "No services available"}</option>}
          {state.services.map((name) => (
            <option key={name}>{name}</option>
          ))}
        </Select>
        <p className="text-xs text-muted-foreground">
          Choose Blue-green for this service in Settings → Workspace → Strategies. Recreate and starts with no running container skip migrations.
        </p>
        {!available && (
          <p id="migration-unavailable" className="text-xs text-muted-foreground">
            {service
              ? `${service} is unavailable. Choose another service or clear the migration.`
              : "Enable a service in this stack to set a migration."}
          </p>
        )}
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="migration-command">Command</Label>
        <Textarea
          id="migration-command"
          disabled={!!pending}
          className="min-h-26 font-mono"
          placeholder={"php\nartisan\nmigrate\n--force"}
          value={command}
          onChange={(e) => setCommand(e.target.value)}
        />
        <p className="text-xs text-muted-foreground">The program and each argument on its own line. It runs directly, not in a shell.</p>
      </div>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <div className="flex justify-end gap-2">
        {state.migration && can("deploy-migrations.Clear") && (
          <Button type="button" variant="outline" disabled={!!pending} onClick={() => void apply("clear")}>
            {pending === "clear" ? "Clearing…" : "Clear"}
          </Button>
        )}
        <Button type="submit" disabled={!!pending || !available || splitCommand(command).length === 0}>
          {pending === "save" ? "Saving…" : "Save"}
        </Button>
      </div>
    </form>
  );
}

/** The stack.actions placement: sets, changes or clears the migration a rollout runs before it switches the stack's service. */
export default function MigrationsAction({ stack }) {
  if (!can("deploy-migrations.Get") || !can("deploy-migrations.Set")) return null;
  const edit = async () => {
    const name = stack.name || stack.id;
    const result = await openDialog((close) => <MigrationForm stack={stack.id} close={close} />, {
      title: `Migrations for ${name}`,
      description: "Blue-green runs this command in the replacement image before switching traffic, including on rollback. A failure stops the switch.",
    });
    if (result) toast(`${result} the migration for ${name}`, { tone: "success" });
  };
  return (
    <Button size="sm" variant="outline" onClick={() => void edit()}>
      Migrations
    </Button>
  );
}
