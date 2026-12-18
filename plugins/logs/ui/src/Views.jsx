import { useState } from "react";
import { host, toast } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Input } from "/sdk/bandstand/input.js";
import { readPreference, savePreference } from "./preferences.js";
import { encodeView, decodeView } from "./views.js";

function readSaved(key) {
  const saved = readPreference(key);
  return Array.isArray(saved) ? saved.filter((v) => typeof v?.name === "string" && typeof v.view === "string") : [];
}

export default function Views({ query, end, apply }) {
  const key = "views:" + query.stack;
  const [saved, setSaved] = useState(() => readSaved(key));
  const [name, setName] = useState("");
  const [paste, setPaste] = useState("");
  const [error, setError] = useState("");
  const save = (next) => {
    if (savePreference(key, next)) {
      setSaved(next);
      setName("");
      setError("");
    } else {
      setError("This device could not save the view.");
    }
  };
  const open = (text) => {
    try {
      apply(decodeView(text.trim(), query.stack));
      setPaste("");
      setError("");
    } catch (e) {
      setError(e.message);
    }
  };
  const copy = async () => {
    try {
      await host.copyText(encodeView({ ...query, end: end || query.end }));
      toast("View copied. Paste it into Views on the other device.", { tone: "success" });
    } catch {
      setError("Could not copy this view. Check clipboard access.");
    }
  };
  const label = name.trim();
  return (
    <section className="log-views" aria-label="Saved views">
      <div className="log-tools">
        <Input aria-label="View name" placeholder="Name this search" maxLength={60} value={name} onChange={(e) => setName(e.target.value)} />
        <Button size="sm" disabled={!label} onClick={() => save([...saved.filter((s) => s.name !== label), { name: label, view: encodeView(query) }])}>
          {saved.some((s) => s.name === label) ? "Replace" : "Save"}
        </Button>
        <Button size="sm" variant="outline" onClick={copy}>Copy view</Button>
        <Input aria-label="Shared view" placeholder="Paste a shared view" value={paste} onChange={(e) => setPaste(e.target.value)} />
        <Button size="sm" disabled={!paste.trim()} onClick={() => open(paste)}>Open</Button>
      </div>
      <p className="log-muted">Saved searches stay on this device. A copied view includes your filters and time range. It opens on the recipient’s selected stack.</p>
      {error && <p role="alert">{error}</p>}
      {!!saved.length && <div className="log-tools">{saved.map((s) => (
        <span key={s.name} className="log-saved">
          <Button size="sm" variant="ghost" onClick={() => open(s.view)}>{s.name}</Button>
          <Button size="icon-sm" variant="ghost" aria-label={`Remove ${s.name}`} onClick={() => save(saved.filter((item) => item !== s))}>×</Button>
        </span>
      ))}</div>}
    </section>
  );
}
