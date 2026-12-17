import { useCallback, useState } from "react";
import type { TagEdit } from "./api";
import { readJSONPreference, stringList, writePreference } from "./preferences";
import { selectTagRow, type TagGroupRow, type TagRow } from "./tags";

type Draft = { edit: TagEdit; text: string; saving?: boolean; error?: string };
export type TagEditorState = {
  draft?: Draft;
  update: (change: Partial<Draft> | null) => void;
};

// Details move between rows or into a side panel as groups close and the window resizes.
function useTagDrafts() {
  const [drafts, setDrafts] = useState(new Map<string, Draft>());
  return (id: string): TagEditorState => ({
    draft: drafts.get(id),
    update(change) {
      setDrafts((previous) => {
        const next = new Map(previous);
        if (change === null) next.delete(id);
        else next.set(id, { edit: { add: [], remove: [] }, text: "", ...previous.get(id), ...change });
        return next;
      });
    },
  });
}

export function useTagGroups(pinKey: string, availableTags: string[]) {
  const editorFor = useTagDrafts();
  const [pinned, setPinned] = useState(() => new Set(stringList(readJSONPreference(pinKey))));
  const [collapsed, setCollapsed] = useState<Set<string | null>>(() => new Set());
  const [selectedTags, setSelectedTags] = useState<string[]>([]);
  const [selection, setSelection] = useState<{ name: string; path?: string | null }>();
  const select = useCallback((name: string, path?: string | null) => setSelection({ name, path }), []);
  const activeTags = selectedTags.filter((tag) => availableTags.includes(tag));
  const resetGroups = () => setCollapsed(new Set());
  const filterTags = useCallback((next: string[]) => {
    setSelectedTags(next);
    setCollapsed(new Set());
  }, []);

  function forRows<T extends { name: string }>(rows?: TagRow<T>[]) {
    const selectedRow = rows && selectTagRow(rows, selection?.name, selection?.path);

    // The first visible item can have an open editor before the user clicks a row.
    function rememberSelection() {
      if (selectedRow) select(selectedRow.item.name, selectedRow.path);
    }

    const groupControls = ({ path }: TagGroupRow) => ({
      expanded: !collapsed.has(path),
      pinned: path !== null && pinned.has(path),
      onToggleGroup: (path: string | null) => {
        rememberSelection();
        const next = new Set(collapsed);
        if (!next.delete(path)) next.add(path);
        setCollapsed(next);
      },
      onTogglePin: (path: string) => {
        rememberSelection();
        const next = new Set(pinned);
        if (!next.delete(path)) next.add(path);
        setPinned(next);
        writePreference(pinKey, JSON.stringify([...next]));
      },
    });
    return { selectedRow, groupControls };
  }

  return { activeTags, filterTags, resetGroups, pinned, collapsed, select, selectedName: selection?.name, forRows, editorFor };
}
