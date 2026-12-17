import { useEffect, useMemo, useState } from "react";
import { appUpdateApi } from "@/lib/api";
import { capabilities, onEvent } from "@/lib/host";
import { liveSnapshot } from "@/lib/liveSnapshot";
import { readPreference, writePreference } from "@/lib/preferences";

export function useUpdateInfo<T>(topic: string, read?: () => Promise<T>) {
  const [info, setInfo] = useState<T>();
  useEffect(() => {
    if (!read) return;
    // Background checks are optional. Manual checks report failures in Settings.
    return liveSnapshot<T>(
      (receive) => onEvent(topic, (event) => receive(event.data as T)),
      read,
      setInfo,
      () => undefined,
    );
  }, [topic, read]);
  return [read ? info : undefined, setInfo] as const;
}

export function useAppUpdates() {
  return useUpdateInfo("app:update", capabilities.updates ? appUpdateApi.state : undefined);
}

// Keep a session copy per target when storage is blocked.
export function useUpdateDismissal(key: string) {
  const saved = useMemo(() => readPreference(key), [key]);
  const [session, setSession] = useState<Record<string, string>>({});
  const dismiss = (version: string) => {
    writePreference(key, version);
    setSession((old) => ({ ...old, [key]: version }));
  };
  return [session[key] ?? saved, dismiss] as const;
}
