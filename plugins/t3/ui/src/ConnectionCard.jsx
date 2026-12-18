import { useEffect, useState } from "react";
import { can, call, cancelJob, ConfirmButton, host, InlineStatus, onEvent, Select, useFeature, useJob } from "@stack-orchestrator/ui-sdk";
import { Badge } from "/sdk/bandstand/badge.js";
import { Button } from "/sdk/bandstand/button.js";
import { Input } from "/sdk/bandstand/input.js";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";
import { useStatusChange } from "./hooks.js";
import { modelKey, T3Button } from "./parts.jsx";
import "./style.css";

/** The sign-in to T3 Code and the models a handoff uses. compact is the setup step's shorter text. */
export function ConnectionCard({ compact = false }) {
  const { status, change, busy, error: saveError } = useStatusChange();
  const [jobId, setJobId] = useState(null);
  const [starting, setStarting] = useState(false);
  const { job, lines } = useJob(jobId);
  const [pending, setPending] = useState(null);
  const [error, setError] = useState(null);

  // A job the app has not heard of yet counts as running.
  const running = starting || (jobId !== null && (!job || job.status === "running"));
  const finished = jobId !== null && !running;
  const { reload } = status;

  useEffect(() => {
    if (!running) {
      setPending(null);
      return;
    }
    // The code arrives as an event; the read only fills in a code made before this card listened.
    let acceptRead = true;
    const stop = onEvent("t3.signin", (code) => {
      acceptRead = false;
      setPending(code);
    });
    call("t3.PendingCode").then(
      (code) => acceptRead && setPending(code),
      (failure) => acceptRead && setError(failure.message),
    );
    return () => {
      acceptRead = false;
      stop();
    };
  }, [running]);

  useEffect(() => {
    if (finished) reload();
  }, [finished, jobId, reload]);

  const start = async () => {
    setError(null);
    setStarting(true);
    try {
      setJobId((await call("t3.Connect")).id);
    } catch (failure) {
      setError(failure.message);
    } finally {
      setStarting(false);
    }
  };

  const current = status.data;
  const jobError = job?.status === "failed" ? job.error || "The sign-in failed. See the Jobs tab for its log." : null;
  const shownError = error ?? saveError ?? jobError;

  if (current && !can("t3.Connect")) {
    return <p>{current.connected ? "Connected to T3 Code" : "T3 Code is disconnected"}</p>;
  }
  return (
    <fieldset disabled={busy} className="flex min-w-0 flex-col gap-4">
      {status.error && <p className="text-sm text-destructive">{status.error}</p>}
      {shownError && (
        <p role="alert" className="text-sm text-destructive">
          {shownError}
        </p>
      )}

      {!current ? (
        <InlineStatus text="Checking the T3 connection…" busy />
      ) : running ? (
        <SignInProgress lines={lines} pending={pending} onCancel={jobId ? () => change(() => cancelJob(jobId)) : undefined} />
      ) : current.connected ? (
        <ConnectedView status={current} onChange={change} onReconnect={start} onRefresh={reload} />
      ) : (
        <NotConnected status={current} compact={compact} onConnect={start} onChange={change} />
      )}

      {current && !running && <AddressSetting status={current} onChange={change} />}
    </fieldset>
  );
}

function NotConnected({ status, compact, onConnect, onChange }) {
  return (
    <div className="flex flex-col gap-3">
      {status.expired && (
        <p className="text-sm text-muted-foreground">Your T3 sign-in has expired. Renew it to keep handing off work.</p>
      )}
      {status.problem && <p className="text-sm text-muted-foreground">{status.problem}</p>}
      {!status.installed ? (
        <p className="text-sm text-muted-foreground">
          T3 Code was not found at {status.preferences.baseUrl}. Start it, or set its address below.
        </p>
      ) : !status.cliFound ? (
        <p className="text-sm text-muted-foreground">
          Approve the connection in your browser. If asked for a code, create one in T3 Code under Settings → Sharing &amp; access.
        </p>
      ) : (
        <ol className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
          {!compact && <li>Click Connect to get a one-time sign-in code.</li>}
          <li>Copy the code to open the approval page in your browser.</li>
          <li>
            Paste the code if asked, then choose your access level and approve.
            Handoffs need <span className="font-medium text-foreground">Supervised</span> or higher.
          </li>
        </ol>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {status.installed && (
          <T3Button onClick={onConnect}>{status.expired ? "Renew sign-in" : "Connect T3 Code"}</T3Button>
        )}
        {status.hasSignIn && (
          <ConfirmButton
            label="Forget sign-in"
            title="Forget this T3 sign-in?"
            description="Stack Orchestrator forgets its sign-in so you can connect again. To revoke access on T3's side, use Settings → Sharing & access."
            confirmLabel="Forget"
            confirmVariant="destructive"
            onConfirm={() => void onChange(() => call("t3.Disconnect"))}
          />
        )}
      </div>
    </div>
  );
}

function SignInProgress({ lines, pending, onCancel }) {
  const code = pending?.code ? pending : null;
  const approval = pending?.approvalUrl;
  const [copied, setCopied] = useState(false);
  const [opened, setOpened] = useState(false);
  const [actionError, setActionError] = useState(null);

  // The approval page opens once the code is copied, or the user goes on without it.
  const open = async (action) => {
    setActionError(null);
    try {
      await action();
      setOpened(true);
      return true;
    } catch (failure) {
      setActionError(failure.message);
      return false;
    }
  };
  const copy = async () => {
    const done = await open(async () => {
      await host.copyText(code.code);
      await call("t3.OpenApprovalPageFor", code.code);
    });
    setCopied(done);
  };

  const waitingForCopy = code !== null && !opened;

  return (
    <div className="flex flex-col gap-3 rounded-md border p-3">
      <InlineStatus
        text={waitingForCopy ? "Copy the code to continue" : "Waiting for your approval in the browser…"}
        busy={!waitingForCopy}
      />

      {code && (
        <div className="flex flex-col gap-2 rounded-md border border-[#3b3f8c]/40 bg-[#141a48]/5 p-3">
          <p className="text-xs text-muted-foreground">
            One-time sign-in code, valid until {new Date(code.expiresAt).toLocaleTimeString()}.
          </p>
          <div className="flex flex-wrap items-center gap-2">
            <code className="select-all break-all rounded bg-muted px-2 py-1 font-mono text-sm">{code.code}</code>
            <Button size="sm" variant="outline" onClick={() => void copy()}>
              {copied ? "Copied" : "Copy code"}
            </Button>
          </div>
          {waitingForCopy && (
            <button
              type="button"
              className="w-fit text-xs text-muted-foreground underline underline-offset-2"
              onClick={() => void open(() => call("t3.OpenApprovalPage"))}
            >
              Open the approval page without copying
            </button>
          )}
          {actionError && <p className="text-xs text-destructive">{actionError}</p>}
        </div>
      )}

      {approval && (
        <div className="flex flex-col gap-2">
          <p className="text-xs text-muted-foreground">If the approval page did not open, copy this link into your browser:</p>
          <code className="break-all rounded bg-muted px-2 py-1 font-mono text-xs">{approval}</code>
        </div>
      )}

      {lines.length > 0 && (
        <ul className="flex flex-col gap-1 text-xs text-muted-foreground">
          {lines.map((line, i) => (
            <li key={i}>{line}</li>
          ))}
        </ul>
      )}

      <div>
        <Button size="sm" variant="ghost" disabled={!onCancel} onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

function ConnectedView({ status, onChange, onReconnect, onRefresh }) {
  const handoffs = useFeature("handoffs");
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="secondary">Connected</Badge>
        {status.ceiling && <span className="text-sm">Approved up to {status.ceilingLabel}</span>}
      </div>
      {status.problem ? (
        <p className="text-sm text-muted-foreground">{status.problem}.</p>
      ) : handoffs ? (
        <HandoffModels status={status} onChange={onChange} />
      ) : (
        <p className="text-sm text-muted-foreground">Handoffs to T3 threads need the Handoff plugin.</p>
      )}

      <div className="flex flex-wrap gap-2">
        {status.problem && status.ceiling && (
          <Button size="sm" variant="outline" onClick={onRefresh}>
            Check for models
          </Button>
        )}
        <Button size="sm" variant="outline" onClick={onReconnect}>
          Reconnect
        </Button>
        <ConfirmButton
          label="Disconnect"
          title="Disconnect T3 Code?"
          description="Stack Orchestrator forgets its sign-in. You can connect again later, including to a different T3 address. To revoke access on T3's side, use Settings → Sharing & access."
          confirmLabel="Disconnect"
          confirmVariant="destructive"
          onConfirm={() => void onChange(() => call("t3.Disconnect"))}
        />
      </div>
    </div>
  );
}

/** The models a handoff uses, which matter only while the Handoff plugin runs. */
function HandoffModels({ status, onChange }) {
  const prefs = status.preferences;
  const options = useCall("t3.Options", "");
  if (options.error || options.data?.problem) {
    return (
      <div className="flex flex-wrap items-center gap-2">
        <p role="alert" className="text-sm text-muted-foreground">{options.error || `${options.data.problem}.`}</p>
        <Button size="sm" variant="outline" disabled={options.loading} onClick={options.reload}>
          Try again
        </Button>
      </div>
    );
  }
  if (!options.data) return <InlineStatus text="Loading models…" busy />;
  const models = options.data.models ?? [];
  const slots = Array.from({ length: status.maxBackups }, (_, i) => i);

  const save = (next) => onChange(() => call("t3.SetPreferences", { ...prefs, ...next }));
  const modelOptions = models.map((m) => (
    <option key={modelKey(m)} value={modelKey(m)}>
      {m.label} ({m.providerName})
    </option>
  ));
  const refOf = (key) => {
    const m = models.find((m) => modelKey(m) === key);
    return { providerInstanceId: m?.providerInstanceId ?? "", model: m?.model ?? "" };
  };
  const keyOf = (m) => (m?.providerInstanceId && m.model ? modelKey(m) : "");

  return (
    <>
      {status.limited && (
        <p className="text-sm text-muted-foreground">
          To run handoffs in Auto, reconnect and approve Auto in T3 Code.
        </p>
      )}

      <div className="grid gap-3 sm:grid-cols-2">
        <label className="flex flex-col gap-1 text-sm">
          <span className="font-medium">Default model</span>
          <Select value={keyOf(prefs)} onChange={(v) => void save(refOf(v))}>
            <option value="">Ask each time</option>
            {modelOptions}
          </Select>
        </label>
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
        {slots.map((i) => (
          <label key={i} className="flex flex-col gap-1 text-sm">
            <span className="font-medium">Backup model {i + 1}</span>
            <Select
              value={keyOf(prefs.backupModels[i])}
              onChange={(v) => {
                const keys = slots.map((j) => (j === i ? v : keyOf(prefs.backupModels[j])));
                void save({ backupModels: keys.filter((k) => k !== "").map(refOf) });
              }}
            >
              <option value="">None</option>
              {modelOptions}
            </Select>
          </label>
        ))}
      </div>
      <p className="text-xs text-muted-foreground">
        If a handoff fails, the next backup is tried in order, with a note to check the repo first.
      </p>
    </>
  );
}

/** The T3 address the app talks to. Changing it means a new sign-in. */
function AddressSetting({ status, onChange }) {
  const [address, setAddress] = useState(status.preferences.baseUrl);
  useEffect(() => setAddress(status.preferences.baseUrl), [status.preferences.baseUrl]);
  const dirty = address.trim() !== status.preferences.baseUrl;

  return (
    <details className="text-sm">
      <summary className="cursor-pointer text-muted-foreground">T3 address</summary>
      <form
        className="mt-2 flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          void onChange(() => call("t3.SetPreferences", { ...status.preferences, baseUrl: address.trim() }));
        }}
      >
        <Input
          value={address}
          onChange={(e) => setAddress(e.target.value)}
          className="w-72 font-mono text-xs"
          aria-label="T3 address"
        />
        <Button type="submit" size="sm" variant="outline" disabled={!dirty}>
          Save address
        </Button>
        <span className="basis-full text-xs text-muted-foreground">
          A new address needs a new sign-in. Connecting there replaces your saved sign-in.
        </span>
      </form>
    </details>
  );
}
