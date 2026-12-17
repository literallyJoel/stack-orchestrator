import { useEffect, useState } from "react";
import { can, call, ConfirmButton, InlineStatus, onEvent } from "@stack-orchestrator/ui-sdk";
import { Badge } from "/sdk/bandstand/badge.js";
import { Button } from "/sdk/bandstand/button.js";
import { Switch } from "/sdk/bandstand/switch.js";
import { Actions } from "./Actions.jsx";
import { Audit } from "./Audit.jsx";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";
import { Step, TONE } from "./parts.jsx";

export function McpCard() {
  const status = useCall("mcp.Status");
  const audit = useCall("mcp.Audit", 15);
  const actions = useCall("mcp.Actions");
  const [draft, setDraft] = useState(null);
  const [review, setReview] = useState(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(null);
  const [notice, setNotice] = useState(null);

  const reloadStatus = status.reload;
  const reloadActions = actions.reload;
  const reloadAudit = audit.reload;
  const refresh = () => {
    reloadStatus();
    reloadActions();
  };
  useEffect(() => {
    const stopStatus = onEvent("mcp.changed", reloadStatus);
    const stopActions = onEvent("mcp.actions", reloadActions);
    // Agents call without the app knowing, so the plugin says when one was logged.
    const stopAudit = onEvent("mcp.audit", reloadAudit);
    return () => {
      stopStatus();
      stopActions();
      stopAudit();
    };
  }, [reloadStatus, reloadActions, reloadAudit]);

  const run = async (fn) => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      await fn();
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };

  const st = status.data;
  if (status.error) return <p className="text-sm text-destructive">{status.error}</p>;
  if (!st) return <InlineStatus text="Checking agent connection…" busy />;

  if (!can(st.enabled ? "mcp.Disable" : "mcp.Enable")) {
    return (
      <div className="grid gap-3">
        <p>Agent connection is {st.running ? "running" : st.enabled ? "enabled but stopped" : "off"}.</p>
        <Actions actions={actions.data ?? []} />
        <Audit entries={audit.data ?? []} />
      </div>
    );
  }

  const chosen = draft ?? st.targets;
  const changes = countChanges(st.targets, chosen);
  const setAgent = (id, on) => {
    const next = { agents: on ? [...chosen.agents, id] : chosen.agents.filter((a) => a !== id) };
    setReview(null);
    setNotice(null);
    setDraft(countChanges(st.targets, next) ? next : null);
  };

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-col gap-3">
        <Step n={1} title="Turn on the connection" />
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border p-3">
          <div className="flex flex-col gap-0.5">
            <span className="text-sm font-medium">{st.enabled ? (st.running ? "On" : "On, but not running") : "Off"}</span>
            <span className="font-mono text-xs text-muted-foreground">{st.url}</span>
          </div>
          {st.enabled ? (
            <ConfirmButton
              label="Turn off"
              title="Turn off the agent connection?"
              description="Agents lose access to Stack Orchestrator, and it is removed from every agent config it was added to."
              confirmLabel="Turn off"
              confirmVariant="destructive"
              disabled={busy}
              onConfirm={() =>
                void run(async () => {
                  await call("mcp.Disable");
                  setDraft(null);
                  refresh();
                })
              }
            />
          ) : (
            <Button
              disabled={busy}
              onClick={() =>
                void run(async () => {
                  await call("mcp.Enable");
                  refresh();
                })
              }
            >
              Turn on
            </Button>
          )}
        </div>
      </div>

      {st.enabled && (
        <>
          <div className="flex flex-col gap-3">
            <Step
              n={2}
              title="Choose which agents connect"
              hint="Connect now updates the agent’s config immediately, including for terminal sessions. Use the switches to review changes before applying them."
            />
            <ul className="divide-y overflow-hidden rounded-md border">
              {st.agents.map((a) => {
                const on = chosen.agents.includes(a.id);
                const badge = stateBadge(a.state, on);
                return (
                  <li key={a.id} className="flex flex-col gap-1 px-4 py-3">
                    <span className="text-sm font-medium">{a.name}</span>
                    <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                      <span className="min-w-0 flex-1 basis-52 text-xs text-muted-foreground [overflow-wrap:anywhere]">
                        {a.problem || a.path}
                      </span>
                      <div className="flex flex-wrap items-center gap-2">
                        {a.state !== "current" && !on && !changes && (
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={busy}
                            onClick={() =>
                              void run(async () => {
                                await call("mcp.Connect", a.id);
                                refresh();
                              })
                            }
                          >
                            Connect now
                          </Button>
                        )}
                        <Badge className={badge.tone}>{badge.label}</Badge>
                        <Switch
                          checked={on}
                          disabled={busy}
                          aria-label={`Connect ${a.name}`}
                          onCheckedChange={(v) => setAgent(a.id, v)}
                        />
                      </div>
                    </div>
                  </li>
                );
              })}
            </ul>

            {changes > 0 && (
              <div className="flex flex-col gap-3 rounded-md border border-primary/40 bg-primary/5 p-3">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <span className="text-sm">
                    {changes} unapplied {changes === 1 ? "change" : "changes"}
                  </span>
                  <div className="flex gap-2">
                    <Button variant="ghost" size="sm" disabled={busy} onClick={() => setDraft(null)}>
                      Discard
                    </Button>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={busy}
                      onClick={() => void run(async () => setReview(await call("mcp.Preview", chosen)))}
                    >
                      Review
                    </Button>
                    <Button
                      size="sm"
                      disabled={busy || review === null}
                      onClick={() =>
                        void run(async () => {
                          await call("mcp.Apply", chosen);
                          setDraft(null);
                          setReview(null);
                          setNotice("Saved. Agents pick this up the next time they start.");
                          refresh();
                        })
                      }
                    >
                      Apply
                    </Button>
                  </div>
                </div>
                {review && (
                  <div className="flex flex-col gap-3">
                    <p className="text-xs text-muted-foreground">These entries will be written. The token is hidden here.</p>
                    {review.map((c) => (
                      <div key={c.path} className="flex flex-col gap-1">
                        <span className="text-xs font-medium">
                          {c.target} <span className="font-mono font-normal text-muted-foreground">{c.path}</span>
                        </span>
                        <pre className="overflow-auto rounded-md border bg-background p-2 text-xs">{c.snippet}</pre>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
            {notice && <p className="text-xs text-muted-foreground">{notice}</p>}
          </div>

          <div className="flex flex-col gap-3">
            <Step n={3} title="Decide what asks you first" hint="Read-only actions never ask." />
            <Actions
              actions={actions.data ?? []}
              disabled={busy}
              onAsk={(name, ask) =>
                void run(async () => {
                  await call("mcp.SetConfirmation", name, ask);
                  reloadActions();
                })
              }
            />
          </div>

          <div className="flex flex-col gap-3">
            <Step n={4} title="Recent activity" hint="Recent agent calls, plugin requests and web actions appear here." />
            <Audit entries={audit.data ?? []} />
          </div>
        </>
      )}

      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}

function stateBadge(state, chosen) {
  if (state === "stale") return { label: "Out of date", tone: TONE.amber };
  if (state === "current") return chosen ? { label: "Connected", tone: TONE.green } : { label: "Set up outside the app", tone: TONE.blue };
  return { label: "Not connected", tone: TONE.neutral };
}

function countChanges(a, b) {
  const differ = (x, y) => x.filter((v) => !y.includes(v)).length + y.filter((v) => !x.includes(v)).length;
  return differ(a.agents, b.agents);
}
