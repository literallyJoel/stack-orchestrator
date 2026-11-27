import { useServerKey } from "@/lib/serverConnection";
import { useTagGroups } from "./useTagGroups";
import { useCallback, useState } from "react";
import { api, type TagKind, type TagMap } from "@/lib/api";
import { groupedTagRows, matchesTags, selectTagRow, tagLabel, tagSuggestionsFor, tagsForItem, type TagRow } from "@/lib/tags";

export type TagPanelProps = {
  workspaceRoot?: string;
  itemTags?: TagMap;
  onTagsChanged?: () => void;
};

export type TaggedItem<T> = { name: string; tags: string[]; value: T };

export function useTagBrowser(kind: TagKind, { workspaceRoot, itemTags, onTagsChanged }: TagPanelProps, stack = "") {
  const pinKey = useServerKey(`stack-item-pins:${JSON.stringify([kind, workspaceRoot, stack])}`);
  const [update, setUpdate] = useState<{ previous?: TagMap; tags: TagMap }>();

  const [selection, setSelection] = useState<{ name: string; path?: string | null }>();
  const select = useCallback((name: string, path?: string | null) => setSelection({ name, path }), []);

  const tags = update && update.previous === itemTags ? update.tags : itemTags;
  const availableTags = tagSuggestionsFor(tags);
  const groups = useTagGroups(pinKey, availableTags);
  const tagsFor = (name: string) => tagsForItem(tags, name);
  const save = async (id: string, tags: string[]) => {
    const saved = await api.setTags(kind, stack, id, tags);
    setUpdate({ previous: itemTags, tags: saved });
    onTagsChanged?.();
  };

  return {
    availableTags,
    ...groups,
    tagsFor,
    save,
    matches: (name: string) => matchesTags(tagsFor(name), groups.activeTags),
    searchTerms: (name: string) => tagsFor(name).flatMap((tag) => [tag, tagLabel(tag)]),
    select,
    browse<T>(all: T[], visible: T[], nameOf: (item: T) => string, first?: T) {
      let rows: TagRow<TaggedItem<T>>[] | undefined;
      if (all.some((item) => tagsFor(nameOf(item)).length > 0)) {
        rows = groupedTagRows(visible.map((value) => ({ name: nameOf(value), tags: tagsFor(nameOf(value)), value })), groups.pinned, groups.collapsed);
      }
      const selectedRow = rows && selectTagRow(rows, selection?.name, selection?.path);
      const selected = rows ? selectedRow?.item.value : visible.find((item) => nameOf(item) === selection?.name) ?? first;
      return { rows, selectedRow, selected };
    },
  };
}
