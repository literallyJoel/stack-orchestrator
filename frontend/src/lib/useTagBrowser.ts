import { useServerKey } from "@/lib/serverConnection";
import { useTagGroups } from "./useTagGroups";
import { useState } from "react";
import { api, type TagEdit, type TagKind, type TagMap } from "@/lib/api";
import { groupedTagRows, matchesTags, tagLabel, tagSuggestionsFor, tagsForItem, type TagRow } from "@/lib/tags";

export type TagPanelProps = {
  workspaceRoot?: string;
  itemTags?: TagMap;
  onTagsChanged?: () => void;
};

export type TaggedItem<T> = { name: string; tags: string[]; value: T };

export function useTagBrowser(kind: TagKind, { workspaceRoot, itemTags, onTagsChanged }: TagPanelProps, stack = "") {
  const pinKey = useServerKey(`stack-item-pins:${JSON.stringify([kind, workspaceRoot, stack])}`);
  const [update, setUpdate] = useState<{ previous?: TagMap; tags: TagMap }>();

  const tags = update && update.previous === itemTags ? update.tags : itemTags;
  const availableTags = tagSuggestionsFor(tags);
  const groups = useTagGroups(pinKey, availableTags);
  const tagsFor = (name: string) => tagsForItem(tags, name);
  const save = async (id: string, edit: TagEdit) => {
    const saved = await api.editTags(kind, stack, id, edit);
    setUpdate({ previous: itemTags, tags: saved });
    onTagsChanged?.();
  };

  return {
    availableTags,
    ...groups,
    tagsFor,
    editorProps(id: string, path?: string | null) {
      return {
        tags: tagsFor(id),
        suggestions: availableTags,
        editor: groups.editorFor(id),
        onSave: (edit: TagEdit) => {
          groups.select(id, path);
          return save(id, edit);
        },
      };
    },
    matches: (name: string) => matchesTags(tagsFor(name), groups.activeTags),
    searchTerms: (name: string) => tagsFor(name).flatMap((tag) => [tag, tagLabel(tag)]),
    browse<T>(all: T[], visible: T[], nameOf: (item: T) => string, first?: T) {
      let rows: TagRow<TaggedItem<T>>[] | undefined;
      if (all.some((item) => tagsFor(nameOf(item)).length > 0)) {
        rows = groupedTagRows(visible.map((value) => ({ name: nameOf(value), tags: tagsFor(nameOf(value)), value })), groups.pinned, groups.collapsed);
      }
      const { selectedRow, groupControls } = groups.forRows(rows);
      const selected = rows ? selectedRow?.item.value : visible.find((item) => nameOf(item) === groups.selectedName) ?? first;
      return { rows, selectedRow, selected, groupControls };
    },
  };
}
