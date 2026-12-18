import { useEffect, useMemo, useState } from "react";
import { useActivity } from "@stack-orchestrator/ui-sdk";
import { useQuery } from "@stack-orchestrator/plugin-ui/useCall.js";
import { defaults } from "./views.js";
import { timeline } from "./timeline.js";

export function useVisibleRefresh({ loading, reload }, interval) {
  useEffect(() => {
    if (!interval || loading) return;
    const refresh = () => { if (!document.hidden) reload(); };
    const timer = setInterval(refresh, interval);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      clearInterval(timer);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [interval, loading, reload]);
}

export function useLogSearch(stack, service, { context, hidden }) {
  const [query, setQuery] = useState(() => defaults(stack, service));
  // Typing edits a draft. Submitting or changing a selector applies it once.
  const [draft, setDraft] = useState(query);
  const [live, setLive] = useState(false);
  const [paused, setPaused] = useState(null);
  const search = useQuery("logs.Search", [query]);
  useVisibleRefresh(search, live && 3000);

  const all = useActivity(200);
  const activity = useMemo(() => (all ?? []).filter((item) => item.stack === stack), [all, stack]);
  const events = useQuery("logs.Recent", [stack], activity[0]?.id);
  const { data, error, loading } = search;
  const recent = events.data;
  const snapshot = useMemo(() => ({ data, error, activity, recent }), [data, error, activity, recent]);
  const visible = paused ?? snapshot;
  const results = useMemo(() => timeline(visible, query, context, hidden), [visible, query, context, hidden]);

  function apply(next) {
    setDraft(next);
    setQuery(next);
    setPaused(null);
    if (next.end) setLive(false);
    search.reload();
  }

  function filter(changes) {
    apply({ ...draft, ...changes });
  }

  function pause() {
    if (!live) return;
    // A request may finish after pause. Freeze markers and messages together.
    setPaused(snapshot);
    setLive(false);
  }

  function resume() {
    filter({ end: undefined });
    setLive(true);
  }

  function refresh() {
    events.reload();
    filter({});
  }

  return {
    ...results, data: visible.data, error: visible.error, loading: !paused && loading,
    query, draft, setDraft, apply, filter, refresh, live, paused: !!paused, pause, resume,
  };
}
