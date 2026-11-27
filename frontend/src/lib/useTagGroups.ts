import { useCallback, useState } from "react";
import { readJSONPreference, stringList, writePreference } from "./preferences";
import type { TagGroupRow } from "./tags";

export function useTagGroups(pinKey: string, availableTags: string[], beforeToggle?: () => void) {
  const [pinned, setPinned] = useState(() => new Set(stringList(readJSONPreference(pinKey))));
  const [collapsed, setCollapsed] = useState<Set<string | null>>(() => new Set());
  const [selectedTags, setSelectedTags] = useState<string[]>([]);
  const activeTags = selectedTags.filter((tag) => availableTags.includes(tag));
  const resetGroups = () => setCollapsed(new Set());
  const filterTags = useCallback((next: string[]) => {
    setSelectedTags(next);
    setCollapsed(new Set());
  }, []);

  const groupControls = ({ path }: TagGroupRow) => ({
    expanded: !collapsed.has(path),
    pinned: path !== null && pinned.has(path),
    onToggleGroup: (path: string | null) => {
      beforeToggle?.();
      const next = new Set(collapsed);
      if (!next.delete(path)) next.add(path);
      setCollapsed(next);
    },
    onTogglePin: (path: string) => {
      beforeToggle?.();
      const next = new Set(pinned);
      if (!next.delete(path)) next.add(path);
      setPinned(next);
      writePreference(pinKey, JSON.stringify([...next]));
    },
  });

  return { activeTags, filterTags, resetGroups, groupControls, pinned, collapsed };
}
