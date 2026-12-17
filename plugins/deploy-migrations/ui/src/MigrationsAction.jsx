import { useEffect, useState } from "react";
import { call, can, openDialog, Select, toast } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Label } from "/sdk/bandstand/label.js";
import { Textarea } from "/sdk/bandstand/textarea.js";
import { joinCommand, splitCommand } from "./command.js";
import "./style.css";

function MigrationForm({ stack, close }) {
  const [state, setState] = useState();
  const [service, setService] = useState("");
  const [command, setCommand] = useState("");
  const [error, setError] = useState();

  useEffect(() => {
    call("deploy-migrations.Get", stack).then(
      (data) => {
        setState(data);
        setService(data.migration?.service ?? data.services[0] ?? "");
        setCommand(joinCommand(data.migration?.command ?? []));
      },
      (e) => setError(e.message),
    );
  }, [stack]);

  const save = async (e) => {
    e.preventDefault();
    try {
      await call("deploy-migrations.Set", stack, service, splitCommand(command));
      close("Saved");
    } catch (err) {
      setError(err.message);
    }
  };
  const clear = async () => {
    try {
      await call("deploy-migrations.Clear", stack);
      close("Cleared");
    } catch (err) {
      setError(err.message);
    }
  };

  if (!state) return <p className={error ? "text-sm text-destructive" : "text-sm text-muted-foreground"}>{error ?? "Loading…"}</p>;
  const available = state.services.includes(service);
  return (
    <form className="flex flex-col gap-3" onSubmit={(e) => void save(e)}>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="migration-service">Service</Label>
        <Select
          id="migration-service"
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
          className="min-h-26 font-mono"
          placeholder={"php\nartisan\nmigrate\n--force"}
          value={command}
          onChange={(e) => setCommand(e.target.value)}
        />
        <p className="text-xs text-muted-foreground">The program and each argument on its own line. It runs directly, not in a shell.</p>
      </div>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <div className="flex justify-end gap-2">
        {state.migration && (
          <Button type="button" variant="outline" onClick={() => void clear()}>
            Clear
          </Button>
        )}
        <Button type="submit" disabled={!available || splitCommand(command).length === 0}>
          Save
        </Button>
      </div>
    </form>
  );
}

/** The stack.actions placement: sets, changes or clears the migration a rollout runs before it switches the stack's service. */
export default function MigrationsAction({ stack }) {
  if (!can("deploy-migrations.Set")) return null;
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
