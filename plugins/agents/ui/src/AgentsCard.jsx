import { useEffect, useEffectEvent, useState } from "react";
import { can, call, ConfirmButton, host, InlineStatus, onEvent, useJobs } from "@stack-orchestrator/ui-sdk";
import { Badge } from "/sdk/bandstand/badge.js";
import { Button } from "/sdk/bandstand/button.js";
import { Input } from "/sdk/bandstand/input.js";
import { Popover, PopoverContent, PopoverTrigger } from "/sdk/bandstand/popover.js";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";
import "./style.css";

const TERMINAL_WATCH_MS = 10 * 60 * 1000;

// Earlier installers offered opencode-ai (v1), which lacks standalone login.
function needsOpenCode2(a) {
  return a.id === "opencode" && a.installed && /^(?:opencode )?v?1\./i.test(a.version);
}

/** Each agent's install and sign-in. compact is the setup step's shorter text. */
export function AgentsCard(props) {
  if (!can("agents.Status")) return <p>Only administrators can view and manage agent accounts.</p>;
  return <AgentAccounts {...props} />;
}

function AgentAccounts({ compact = false }) {
  const agents = useCall("agents.Status");
  const [install, setInstall] = useState(null); // { agent, jobId }, jobId once the job has started
  const job = useJobs().find((entry) => entry.id === install?.jobId);
  const [busy, setBusy] = useState(null);
  const [error, setError] = useState(null);
  const [signingIn, setSigningIn] = useState(null);
  const [terminalSignIn, setTerminalSignIn] = useState(null);

  const installing = install !== null && (!install.jobId || !job || job.status === "running");
  const { reload } = agents;

  const installJob = install?.jobId;
  useEffect(() => {
    if (installJob && !installing) reload();
  }, [installJob, installing, reload]);

  // Terminal sign-in has no completion event. A slow status check must
  // finish before the next poll, since reload discards the previous answer.
  const pollStatus = useEffectEvent(() => {
    if (!agents.loading) reload();
  });
  useEffect(() => {
    if (!terminalSignIn) return;
    const deadline = Date.now() + TERMINAL_WATCH_MS;
    const timer = window.setInterval(() => {
      if (Date.now() >= deadline) setTerminalSignIn(null);
      else pollStatus();
    }, 3000);
    return () => window.clearInterval(timer);
  }, [terminalSignIn]);

  useEffect(() => {
    if (terminalSignIn && agents.data?.find((a) => a.id === terminalSignIn)?.signedIn) setTerminalSignIn(null);
  }, [agents.data, terminalSignIn]);

  const run = async (id, fn) => {
    setBusy(id);
    setError(null);
    try {
      await fn();
      reload();
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy(null);
    }
  };

  const startInstall = async (a) => {
    setError(null);
    setInstall({ agent: a.id });
    try {
      const started = await call("agents.Install", a.id);
      setInstall({ agent: a.id, jobId: started.id });
    } catch (e) {
      setInstall(null);
      setError(e.message);
    }
  };

  const openTerminal = async (id) => {
    await host.openTerminal(await call("agents.SignInCommand", id));
    setTerminalSignIn(id);
  };

  if (agents.error) return <p className="text-sm text-destructive">{agents.error}</p>;
  if (!agents.data) return <InlineStatus text="Looking for agent tools…" busy />;

  const installError = job?.status === "failed" ? job.error || "The install failed. See the Jobs tab for its log." : null;
  const shownError = error ?? installError;

  return (
    <div className="flex flex-col gap-3">
      {!compact && (
        <p className="text-sm text-muted-foreground">
          These sign-ins are separate from your terminal accounts. Installing a tool runs the command shown
          after you confirm it. You choose when to use it.
        </p>
      )}
      <ul className="divide-y overflow-hidden rounded-md border border-border">
        {agents.data.map((a) => (
          <li key={a.id} className="flex flex-col gap-3 px-4 py-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <span className="text-sm font-medium leading-5">{a.name}</span>
              <div className="ml-auto flex min-w-0 items-center gap-2">
                <StatusBadge a={a} installing={installing && install.agent === a.id} />
              </div>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
              <span className="min-w-0 grow basis-52 truncate font-mono text-xs leading-4 text-muted-foreground" title={a.installed ? a.home : a.install}>
                {a.installed ? [a.version, a.home].filter(Boolean).join(" · ") : a.install}
              </span>

              <div className="ml-auto flex flex-wrap items-center justify-end gap-2">
                {needsOpenCode2(a) ? (
                  <>
                    <Button size="sm" variant="outline" onClick={() => void run(a.id, () => host.openURL(a.docs))}>
                      Installation guide
                    </Button>
                    <Button size="sm" disabled={agents.loading} onClick={reload}>Check again</Button>
                  </>
                ) : !a.installed ? (
                  installing && install.agent === a.id ? (
                    <InlineStatus text="Installing…" busy />
                  ) : (
                    <ConfirmButton
                      label="Install"
                      title={`Install ${a.name}?`}
                      description={`Runs "${a.install}" in a login shell, which adds the tool to your npm global folder.${a.npmFound ? "" : " npm was not found, so install Node.js first."}`}
                      confirmLabel="Install"
                      disabled={installing}
                      onConfirm={() => void startInstall(a)}
                    />
                  )
                ) : (
                  <>
                    {signingIn !== a.id && (
                      <SignInButton
                        label={a.signedIn ? "Switch account" : "Sign in"}
                        primary={!a.signedIn}
                        disabled={busy !== null}
                        onSignIn={() => setSigningIn(a.id)}
                        onTerminal={host.capabilities.terminal ? () => void run(a.id, () => openTerminal(a.id)) : undefined}
                      />
                    )}
                    {a.signedIn && (
                      <ConfirmButton
                        label="Log out"
                        title={`Log ${a.name} out of Stack Orchestrator?`}
                        description="This removes the sign-in from the account Stack Orchestrator keeps for this agent. Your machine's own sign-in is not touched."
                        confirmLabel="Log out"
                        confirmVariant="destructive"
                        disabled={busy !== null}
                        onConfirm={() => void run(a.id, () => call("agents.Logout", a.id))}
                      />
                    )}
                  </>
                )}
              </div>
            </div>

            {needsOpenCode2(a) && (
              <p className="text-sm text-muted-foreground">
                This version cannot sign in through Stack Orchestrator. Replace OpenCode 1 with OpenCode 2, then check again.
              </p>
            )}
            {a.installed && !needsOpenCode2(a) && signingIn === a.id && (
              <SignInPanel
                agent={a.id}
                name={a.name}
                onDone={() => {
                  setSigningIn(null);
                  reload();
                }}
                onClose={() => setSigningIn(null)}
                onTerminal={
                  host.capabilities.terminal
                    ? async () => {
                        await openTerminal(a.id);
                        setSigningIn(null);
                      }
                    : undefined
                }
              />
            )}
          </li>
        ))}
      </ul>
      {!compact && (
        <p className="text-xs text-muted-foreground">
          Signing out only removes the account Stack Orchestrator keeps for that agent.
        </p>
      )}
      {shownError && (
        <p role="alert" className="text-sm text-destructive">
          {shownError}
        </p>
      )}
    </div>
  );
}

function SignInPanel({ agent, name, onDone, onClose, onTerminal }) {
  const [snap, setSnap] = useState(null);
  const [retry, setRetry] = useState(0);
  const [pasted, setPasted] = useState("");
  const [error, setError] = useState(null);
  const [copied, setCopied] = useState(null);

  // Changes arrive as events; the answer to Login only fills in what happened before this panel listened.
  useEffect(() => {
    let acceptStart = true;
    const stop = onEvent("agents.login", (change) => {
      if (change.agent !== agent) return;
      acceptStart = false;
      setSnap(change);
    });
    call("agents.Login", agent).then(
      (first) => acceptStart && setSnap(first),
      (failure) => acceptStart && setError(failure.message),
    );
    return () => {
      acceptStart = false;
      stop();
    };
  }, [agent, retry]);

  useEffect(() => {
    if (snap?.state === "done") onDone();
  }, [snap?.state]);

  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(null), 1500);
    return () => window.clearTimeout(timer);
  }, [copied]);

  const attempt = async (action) => {
    setError(null);
    try {
      await action();
    } catch (e) {
      setError(e.message);
    }
  };
  const copy = (what, text) =>
    attempt(async () => {
      await host.copyText(text);
      setCopied(what);
    });
  const submit = () =>
    attempt(async () => {
      await call("agents.LoginSubmit", agent, pasted);
      setPasted("");
    });
  const cancel = () =>
    attempt(async () => {
      await call("agents.LoginCancel", agent);
      onClose();
    });
  const inTerminal = () =>
    attempt(async () => {
      await call("agents.LoginCancel", agent);
      await onTerminal();
    });

  const cancelled = snap?.state === "cancelled";
  if (cancelled || snap?.state === "failed" || (!snap && error)) {
    const restart = () => {
      setSnap(null);
      setError(null);
      setPasted("");
      setCopied(null);
      setRetry((n) => n + 1);
    };
    return (
      <div className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-muted/30 p-4">
        <p role="alert" className="mr-auto text-sm">
          {error || snap?.message || (cancelled ? "Sign-in cancelled." : "The sign-in did not finish.")}
        </p>
        <Button size="sm" variant="outline" onClick={onClose}>Close</Button>
        <Button size="sm" onClick={restart}>Try again</Button>
      </div>
    );
  }
  const running = snap && snap.state !== "done";

  return (
    <div className="flex flex-col gap-3 rounded-md border border-border bg-muted/30 p-4">
      <div className="flex items-center justify-between gap-3">
        <span className="text-sm font-medium">Sign in to {name}</span>
        {running && (
          <Button size="sm" variant="ghost" onClick={() => void cancel()}>
            Cancel
          </Button>
        )}
      </div>

      {!snap && !error && <InlineStatus text="Starting sign-in…" busy />}

      {snap?.url && (
        <div className="flex flex-col gap-2">
          <span className="text-xs text-muted-foreground">Open this page and approve the sign-in.</span>
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" onClick={() => void attempt(() => host.openURL(snap.url))}>
              Open in browser
            </Button>
            <Button size="sm" variant="outline" onClick={() => void copy("link", snap.url)}>
              {copied === "link" ? "Copied" : "Copy link"}
            </Button>
          </div>
        </div>
      )}

      {snap?.code && (
        <div className="flex flex-col gap-2">
          <span className="text-xs text-muted-foreground">Enter this code on that page.</span>
          <div className="flex flex-wrap items-center gap-2">
            <code className="select-all rounded-md border border-border bg-background px-3 py-1.5 font-mono text-base tracking-widest">
              {snap.code}
            </code>
            <Button size="sm" variant="outline" onClick={() => void copy("code", snap.code)}>
              {copied === "code" ? "Copied" : "Copy code"}
            </Button>
          </div>
        </div>
      )}

      {snap?.needsCode && (
        <form
          className="flex flex-col gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void submit();
          }}
        >
          <span className="text-xs text-muted-foreground">If the browser gives you a code, paste it here.</span>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              className="max-w-sm font-mono"
              value={pasted}
              onChange={(e) => setPasted(e.target.value)}
              placeholder="Paste the code"
              aria-label="Sign-in code"
            />
            <Button type="submit" size="sm" disabled={pasted.trim() === ""}>
              Submit
            </Button>
          </div>
        </form>
      )}

      {running && !snap.url && !snap.code && !snap.needsCode && <InlineStatus text="Waiting for the sign-in page…" busy />}
      {running && (snap.url || snap.code) && !snap.message && !snap.needsCode && (
        <InlineStatus text="Waiting for you to approve in the browser…" busy />
      )}
      {running && onTerminal && (
        <div className="flex flex-wrap items-center gap-2 border-t border-border pt-3">
          <span className="text-xs text-muted-foreground">Sign-in blocked, or prefer a terminal?</span>
          <Button size="sm" variant="outline" onClick={() => void inTerminal()}>
            Sign in with Terminal instead
          </Button>
        </div>
      )}
      {snap?.message && !snap.needsCode && <p className="text-xs text-muted-foreground">{snap.message}</p>}
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}

function StatusBadge({ a, installing }) {
  const base = "min-w-0 max-w-full min-h-5 leading-5";
  if (installing) return <Badge variant="outline" className={base}>Installing</Badge>;
  if (!a.installed) return <Badge variant="outline" className={base}>Not installed</Badge>;
  if (needsOpenCode2(a)) return <Badge variant="outline" className={base}>OpenCode 2 required</Badge>;
  if (!a.signedIn) return <Badge variant="outline" className={base}>Not signed in</Badge>;
  return (
    <Badge variant="secondary" className={base}>
      <span className="truncate" title={a.account}>Signed in{a.account ? ` · ${a.account}` : ""}</span>
    </Badge>
  );
}

function SignInButton({ label, primary, disabled, onSignIn, onTerminal }) {
  const [open, setOpen] = useState(false);
  const variant = primary ? "default" : "outline";
  if (!onTerminal) {
    return (
      <Button size="sm" variant={variant} disabled={disabled} onClick={onSignIn}>
        {label}
      </Button>
    );
  }
  return (
    <div className="inline-flex">
      <Button size="sm" variant={variant} className="rounded-r-none" disabled={disabled} onClick={onSignIn}>
        {label}
      </Button>
      {/* A popover, so the menu shows over the cards below it rather than inside this one. */}
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger
          render={<Button size="sm" variant={variant} className="rounded-l-none border-l-0 px-2" aria-label="More sign-in options" disabled={disabled} />}
        >
          <svg viewBox="0 0 24 24" className="size-3.5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="m6 9 6 6 6-6" />
          </svg>
        </PopoverTrigger>
        <PopoverContent align="end" className="w-auto p-1">
          <Button
            variant="ghost"
            size="sm"
            className="justify-start"
            onClick={() => {
              setOpen(false);
              onTerminal();
            }}
          >
            Sign in with Terminal
          </Button>
        </PopoverContent>
      </Popover>
    </div>
  );
}
