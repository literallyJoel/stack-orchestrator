import { useCallback, useEffect, useEffectEvent, useState } from "react";
import { errorMessage } from "./format";

type State<T> = { data?: T; error?: string; loading: boolean };

/**
 * Loads data with `load` and reloads when `refreshKey` changes or `reload` is
 * called. `load` is read from the current render, so pass a fresh closure. The
 * last data stays while a reload runs. Object keys must keep their identity
 * between refreshes, as with a saved settings snapshot.
 */
export function useAsync<T>(load: () => Promise<T>, refreshKey: unknown = 0) {
  const [tick, setTick] = useState(0);
  const [state, setState] = useState<State<T>>({ loading: true });

  const loadCurrent = useEffectEvent(load);
  useEffect(() => {
    let active = true;
    setState((s) => ({ ...s, loading: true }));
    loadCurrent().then(
      (data) => active && setState({ data, loading: false }),
      (e: unknown) => active && setState({ error: errorMessage(e), loading: false }),
    );
    return () => {
      active = false;
    };
  }, [refreshKey, tick]);

  const reload = useCallback(() => {
    setState((s) => ({ ...s, loading: true }));
    setTick((t) => t + 1);
  }, []);
  return { ...state, reload };
}
