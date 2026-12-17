import { useId, useState } from "react";
import { call, onEvent } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Input } from "/sdk/bandstand/input.js";
import { Label } from "/sdk/bandstand/label.js";
import installOffer from "../../desktop/install-offer.txt?raw";
import "./style.css";

const OFFER = installOffer.trim();

export default function TargetForm({ server, onChange, error }) {
  const id = useId();
  const [installing, setInstalling] = useState(false);
  const [draft, setDraft] = useState({ name: server.label ?? "", host: server.settings?.host ?? "", command: server.settings?.command ?? "" });
  const update = (next) => {
    setDraft(next);
    const host = next.host.trim();
    onChange({ ...server, label: next.name.trim() || host, settings: { host, command: next.command.trim() } });
  };
  const change = (field) => (event) => update({ ...draft, [field]: event.target.value });
  return (
    <>
      <div className="grid gap-1.5">
        <Label htmlFor={id + "-name"}>Name</Label>
        <Input disabled={installing} id={id + "-name"} value={draft.name} onChange={change("name")} placeholder="For example, Development VPS" />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor={id + "-host"}>SSH host</Label>
        <Input disabled={installing} id={id + "-host"} value={draft.host} onChange={change("host")} placeholder="you@your-vps" required />
        <p className="text-xs text-muted-foreground">Use a host from your SSH config to pick a different port or identity file.</p>
      </div>
      {error?.includes(OFFER) && (
        <InstallServer key={draft.host.trim()} host={draft.host.trim()} installing={installing} setInstalling={setInstalling}
          onInstalled={(command) => update({ ...draft, command })} />
      )}
      <details open={draft.command ? true : undefined} className="text-sm">
        <summary className="cursor-pointer font-medium">Advanced</summary>
        <div className="mt-2 grid gap-1.5">
          <Label htmlFor={id + "-command"}>Server command</Label>
          <Input disabled={installing} id={id + "-command"} value={draft.command} onChange={change("command")} placeholder="stack-orchestrator-server" />
        </div>
      </details>
    </>
  );
}

function InstallServer({ host, installing, setInstalling, onInstalled }) {
  const [lines, setLines] = useState([]);
  const [missing, setMissing] = useState([]);
  const [failure, setFailure] = useState();
  const [done, setDone] = useState(false);
  const install = async () => {
    setInstalling(true);
    setLines([]);
    setMissing([]);
    setFailure(undefined);
    const stop = onEvent("ssh.installProgress", (line) => setLines((all) => [...all, line]));
    try {
      const result = await call("ssh.InstallServer", { host });
      if (result.missing?.length) {
        setMissing(result.missing);
      } else {
        onInstalled(result.command);
        setDone(true);
      }
    } catch (e) {
      setFailure(e instanceof Error ? e.message : String(e));
    } finally {
      stop();
      setInstalling(false);
    }
  };
  return (
    <div className="grid gap-2 rounded-lg border p-3 text-sm">
      {!done && <p>The server isn't installed on this host.</p>}
      <Button type="button" variant="outline" className="justify-self-start" disabled={installing || done || !host} onClick={() => void install()}>
        {installing ? "Installing…" : OFFER}
      </Button>
      {lines.length > 0 && <pre role="log" className="whitespace-pre-wrap text-xs text-muted-foreground">{lines.join("\n")}</pre>}
      {missing.length > 0 && (
        <div role="alert">
          <p className="font-medium">Nothing was installed. The host needs:</p>
          <ul className="list-disc pl-5">{missing.map((item) => <li key={item}>{item}</li>)}</ul>
        </div>
      )}
      {failure && <p role="alert" className="text-destructive">{failure}</p>}
      {done && <p role="status">Installed. Save the server, then connect.</p>}
    </div>
  );
}
