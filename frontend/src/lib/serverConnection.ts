import { createContext, useContext, useEffect, useState } from "react";
import { capabilities, onEvent } from "@/lib/host";
import { connectionApi, type ConnectionState } from "./api";
import { liveSnapshot } from "./liveSnapshot";
import { errorMessage } from "./format";

// Without transports, the app talks only to the server that serves it, whose
// folders are not this computer's.
const servingServer: ConnectionState = { target: { id: "local", transport: "local" }, label: "this server", local: false, status: "connected" };

/** The connected server; the one on this computer until the app has connected. */
export const ServerContext = createContext<ConnectionState>({ target: { id: "local", transport: "local" }, label: "this computer", local: true, status: "connected" });

/** A storage key for something kept per server. */
export function useServerKey(key: string) {
  const { target } = useContext(ServerContext);
  return target.transport === "local" ? key : JSON.stringify([target.transport, target.settings, key]);
}

export function useServerConnection() {
  const [state, setState] = useState(capabilities.transports ? undefined : servingServer);
  const [error, setError] = useState<string>();
  useEffect(() => capabilities.transports ? liveSnapshot<ConnectionState>(
    (receive) => onEvent("connection:changed", (event) => receive(event.data)),
    connectionApi.state,
    (value) => {
      // Keep the recovery controls mounted while the same server retries.
      setState((previous) => previous?.status === "disconnected" && value.status === "connecting" &&
        previous.target.id === value.target.id && previous.target.transport === value.target.transport
        ? previous : value);
      setError(undefined);
    },
    (failure) => setError(errorMessage(failure)),
  ) : undefined, []);
  return { state, error };
}
