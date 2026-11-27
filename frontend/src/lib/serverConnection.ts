import { useEffect, useState } from "react";
import { Events } from "@wailsio/runtime";
import { connectionApi, type ConnectionState } from "./api";
import { liveSnapshot } from "./liveSnapshot";
import { errorMessage } from "./format";

/** Pins and caches are keyed per server. This app talks to the server on this computer. */
export function useServerKey(key: string) { return key; }

export function useServerConnection() {
  const [state, setState] = useState<ConnectionState>();
  const [error, setError] = useState<string>();
  useEffect(() => liveSnapshot<ConnectionState>(
    (receive) => Events.On("connection:changed", (event) => receive(event.data)),
    connectionApi.state,
    (value) => { setState(value); setError(undefined); },
    (failure) => setError(errorMessage(failure)),
  ), []);
  return { state, error };
}
