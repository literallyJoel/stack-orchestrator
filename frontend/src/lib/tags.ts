export function tagPath(input: string): string {
  return input.split("/").map((part) => part.trim()).filter(Boolean).join("/");
}

export function tagPaths(inputs: string[]): string[] {
  return [...new Set(inputs.map(tagPath).filter(Boolean))];
}

export function tagsForItem(tags: Record<string, string[]> | undefined, name: string) {
  return tagPaths(tags && Object.prototype.hasOwnProperty.call(tags, name) ? tags[name] ?? [] : []);
}

export function tagLabel(path: string): string {
  return path.split("/").join(" / ");
}

export function tagSuggestionsFor(tags: Record<string, string[] | null> | undefined) {
  return tagOptions(tagPaths(Object.values(tags ?? {}).flatMap((paths) => paths ?? [])));
}

export function tagOptions(tags: string[]): string[] {
  const options = new Set<string>();
  for (const tag of tags) {
    let path = tag;
    while (path) {
      options.add(path);
      const last = path.lastIndexOf("/");
      path = last < 0 ? "" : path.slice(0, last);
    }
  }
  return [...options].sort((a, b) => a.localeCompare(b));
}

export function matchesTags(tags: string[], filters: string[]): boolean {
  return filters.every((filter) =>
    tags.some((tag) => tag === filter || tag.startsWith(`${filter}/`)),
  );
}

export type TagGroupRow = { kind: "group"; path: string | null; depth: number; count: number; hidden: boolean };

export type TagRow<T> = TagGroupRow
  | { kind: "item"; path: string | null; depth: number; hidden: boolean; item: T };

type TagGroup<T> = {
  path: string;
  parent?: TagGroup<T>;
  children: TagGroup<T>[];
  items: T[];
  members: Set<string>;
};

export function groupedTagRows<T extends { name: string; tags: string[] }>(
  items: T[],
  pinned: ReadonlySet<string>,
  collapsed: ReadonlySet<string | null>,
): TagRow<T>[] {
  const groups = new Map<string, TagGroup<T>>();
  const roots: TagGroup<T>[] = [];
  const untagged: T[] = [];

  const groupFor = (path: string): TagGroup<T> => {
    const existing = groups.get(path);
    if (existing) return existing;
    const separator = path.lastIndexOf("/");
    const parent = separator < 0 ? undefined : groupFor(path.slice(0, separator));
    const group: TagGroup<T> = { path, parent, children: [], items: [], members: new Set() };
    groups.set(path, group);
    (parent?.children ?? roots).push(group);
    return group;
  };

  for (const item of items) {
    if (!item.tags.length) untagged.push(item);
    for (const tag of item.tags) {
      const group = groupFor(tag);
      group.items.push(item);
      for (let ancestor: TagGroup<T> | undefined = group; ancestor; ancestor = ancestor.parent) {
        ancestor.members.add(item.name);
      }
    }
  }

  const rows: TagRow<T>[] = [];
  const addItems = (items: T[], path: string | null, depth: number, hidden: boolean) => {
    for (const item of items) rows.push({ kind: "item", path, depth, hidden, item: item });
  };

  const addGroups = (siblings: TagGroup<T>[], depth: number, hidden: boolean) => {
    siblings.sort((a, b) => Number(pinned.has(b.path)) - Number(pinned.has(a.path)) || a.path.localeCompare(b.path));
    for (const group of siblings) {
      rows.push({ kind: "group", path: group.path, depth, hidden, count: group.members.size });
      const hideChildren = hidden || collapsed.has(group.path);
      addItems(group.items, group.path, depth + 1, hideChildren);
      addGroups(group.children, depth + 1, hideChildren);
    }
  };

  addGroups(roots, 0, false);
  if (untagged.length > 0) {
    rows.push({ kind: "group", path: null, depth: 0, count: untagged.length, hidden: false });
    addItems(untagged, null, 1, collapsed.has(null));
  }
  return rows;
}

export function selectTagRow<T extends { name: string }>(rows: TagRow<T>[], name?: string | null, path?: string | null) {
  const entries = rows.filter((row) => row.kind === "item");
  return entries.find((row) => row.path === path && row.item.name === name)
    ?? entries.find((row) => !row.hidden && row.item.name === name)
    ?? entries.find((row) => !row.hidden);
}
