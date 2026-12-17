import { useState, type ComponentProps, type ReactNode } from "react";
import { Popover } from "@base-ui/react/popover";
import { ChevronRight, ListFilter, Pin, PinOff } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { TableCell } from "@/components/ui/table";
import type { TagEdit } from "@/lib/api";
import type { TagEditorState } from "@/lib/useTagGroups";
import { tagLabel, tagPaths, type TagGroupRow, type TagRow } from "@/lib/tags";
import { cn } from "@/lib/utils";
import { surfaceClassName } from "@/components/ui/surface";
import { errorMessage } from "@/lib/format";
import { ServiceTagEditor } from "./ServiceTagEditor";

function TagRowContent({ children }: { children: ReactNode }) {
  return <div className="service-row-content"><div>{children}</div></div>;
}

export function tagRowKey(row: TagRow<{name: string}>) {
  return JSON.stringify(row.kind === "group" ? [row.path] : [row.path, row.item.name]);
}

export function tagIndent(depth: number) {
  return { paddingInlineStart: `${0.75 + Math.min(depth, 4) * 0.65}rem` };
}

export function TagGroupHeading({ group, expanded, pinned, onToggleGroup, onTogglePin }: {
  group: TagGroupRow;
  expanded: boolean;
  pinned: boolean;
  onToggleGroup: (path: string | null) => void;
  onTogglePin: (path: string) => void;
}) {
  const { path, depth, count } = group;
  const label = path === null ? "Untagged" : tagLabel(path);
  return (
    <div className="service-group-heading" data-nested={depth > 0 || undefined} style={tagIndent(depth)}>
      <button
        type="button"
        className="service-group-toggle"
        aria-expanded={expanded}
        aria-label={label}
        title={label}
        onClick={() => onToggleGroup(path)}
      >
        <ChevronRight size={15} aria-hidden="true" />
        <span className="min-w-0 flex-1 whitespace-normal [overflow-wrap:anywhere]">{path?.slice(path.lastIndexOf("/") + 1) ?? label}</span>
        <span className="tabular-nums text-muted-foreground" aria-hidden="true">{count}</span>
      </button>
      {path !== null && (
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={`Pin ${label}`}
          aria-pressed={pinned}
          title={pinned ? "Unpin section" : "Pin section"}
          className={pinned ? "text-link" : "text-muted-foreground"}
          onClick={() => onTogglePin(path)}
        >
          {pinned ? <PinOff aria-hidden="true" /> : <Pin aria-hidden="true" />}
        </Button>
      )}
    </div>
  );
}

export function TagFilters({ availableTags, selectedTags, onTagsChange, label = "Filter tags", extra, extraCount = 0, clearExtra }: {
  availableTags: string[];
  selectedTags: string[];
  onTagsChange: (tags: string[]) => void;
  label?: string;
  extra?: ReactNode;
  extraCount?: number;
  clearExtra?: () => void;
}) {
  const count = selectedTags.length + extraCount;

  return (
    <Popover.Root>
      <Popover.Trigger render={<Button variant="outline" size="sm" />}>
        <ListFilter aria-hidden="true" />
        {label}
        {count > 0 && <span className="rounded-full border border-current px-1 text-[0.65rem] leading-tight">{count}</span>}
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner sideOffset={6} align="start" className="z-50">
          <Popover.Popup className={cn(surfaceClassName, "grid max-h-[min(24rem,var(--available-height))] w-64 max-w-[var(--available-width)] gap-2 overflow-auto p-3 text-sm")}>
            {availableTags.length > 0 && (
              <fieldset className="grid gap-1.5">
                <legend className="mb-1 text-xs font-bold">Match all selected tags</legend>
                {availableTags.map((tag) => (
                  <label key={tag} className="flex min-w-0 items-center gap-2 [overflow-wrap:anywhere]">
                    <input
                      type="checkbox"
                      className="size-4 shrink-0 accent-primary"
                      checked={selectedTags.includes(tag)}
                      onChange={(event) => onTagsChange(event.target.checked
                        ? [...selectedTags, tag]
                        : selectedTags.filter((selection) => selection !== tag))}
                    />
                    {tagLabel(tag)}
                  </label>
                ))}
              </fieldset>
            )}
            {extra}
            {count > 0 && (
              <Button variant="ghost" size="sm" className="justify-self-start" onClick={() => { onTagsChange([]); clearExtra?.(); }}>
                Clear filters
              </Button>
            )}
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}

export function ItemTags({ name, tags: assignedTags, label, suggestions, editor, onSave }: {
  name: string;
  tags: string[];
  label: string;
  suggestions: string[];
  editor: TagEditorState;
  onSave: (edit: TagEdit) => Promise<void>;
}) {
  const { draft, update } = editor;
  const { edit, saving, error } = draft ?? {};
  const [openedHere, setOpenedHere] = useState(false);

  const open = () => {
    setOpenedHere(true);
    update({ text: "" });
  };

  const tags = edit
    ? tagPaths([...assignedTags.filter((tag) => !edit.remove.includes(tag)), ...edit.add])
    : assignedTags;

  const changes = (next: string[]): TagEdit => ({
    add: next.filter((tag) => !assignedTags.includes(tag)),
    remove: assignedTags.filter((tag) => !next.includes(tag)),
  });

  const save = async () => {
    if (!draft || saving) return;
    update({ saving: true, error: "" });
    try {
      await onSave(changes(tagPaths([...tags, draft.text])));
      update(null);
    } catch (err) {
      update({ saving: false, error: errorMessage(err) });
    }
  };

  return (
    <section aria-label={label} className="grid gap-2 border-t pt-2">
      <div className="flex items-center justify-between gap-2">
        <h4 className="text-sm font-bold text-muted-foreground">Tags</h4>
        {!draft && (
          <Button type="button" size="sm" variant="outline" onClick={open}>
            {assignedTags.length > 0 ? "Edit tags" : "Add tags"}
          </Button>
        )}
      </div>
      {!draft ? (
        assignedTags.length > 0 && <TagBadges tags={assignedTags} />
      ) : (
        <form className="grid gap-2" onSubmit={(event) => { event.preventDefault(); void save(); }}>
          <ServiceTagEditor
            service={name}
            tags={tags}
            suggestions={suggestions}
            draft={draft.text}
            onChange={(text) => update({ text })}
            onAdd={(tag) => update({ edit: changes([...tags, tag]) })}
            onRemove={(tag) => update({ edit: changes(tags.filter((value) => value !== tag)) })}
            disabled={saving}
            autoFocus={openedHere}
          />
          <p className="text-xs text-muted-foreground">Use / to create a sub-tag.</p>
          {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
          <div className="flex flex-wrap gap-2">
            <Button type="submit" size="sm" disabled={saving}>{saving ? "Saving…" : "Save tags"}</Button>
            <Button type="button" size="sm" variant="ghost" disabled={saving} onClick={() => update(null)}>Cancel</Button>
          </div>
        </form>
      )}
    </section>
  );
}

export function TagTableCell({ children, className, style, ...props }: ComponentProps<typeof TableCell>) {
  return (
    <TableCell className="p-0" {...props}>
      <TagRowContent>
        <div className={cn("p-2", className)} style={style}>{children}</div>
      </TagRowContent>
    </TableCell>
  );
}

export function TagBadges({ tags }: { tags: string[] }) {
  if (tags.length === 0) return null;
  return (
    <span className="flex flex-wrap gap-1">
      {tags.map((tag) => (
        <Badge key={tag} variant="outline" className="h-auto max-w-full whitespace-normal [overflow-wrap:anywhere]">
          {tagLabel(tag)}
        </Badge>
      ))}
    </span>
  );
}


export function TaggedList<T extends { name: string }>({ rows, selected, groupControls, renderItem, inlineDetails, className }: {
  className?: string;
  rows: TagRow<T>[];
  selected?: TagRow<T>;
  groupControls: (group: TagGroupRow) => Omit<ComponentProps<typeof TagGroupHeading>, "group">;
  renderItem: (row: Extract<TagRow<T>, { kind: "item" }>, selected: boolean) => ReactNode;
  inlineDetails?: ReactNode;
}) {
  return (
    <ul className={cn("tagged-list", className)}>
      {rows.map((row) => (
        <li key={tagRowKey(row)} inert={row.hidden} data-collapsed={row.hidden || undefined}>
          <TagRowContent>
            {row.kind === "group" ? (
              <TagGroupHeading group={row} {...groupControls(row)} />
            ) : (
              <>
                {renderItem(row, row === selected)}
                {row === selected && inlineDetails}
              </>
            )}
          </TagRowContent>
        </li>
      ))}
    </ul>
  );
}
