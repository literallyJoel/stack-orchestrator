import { Plus, X } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from "@/components/ui/combobox";
import { tagLabel, tagPath } from "@/lib/tags";

type Props = {
  service: string;
  tags: string[];
  suggestions: string[];
  draft: string;
  onChange: (draft: string) => void;
  onAdd: (tag: string) => void;
  onRemove: (tag: string) => void;
  disabled?: boolean;
  autoFocus?: boolean;
};

export function ServiceTagEditor({ service, tags, suggestions, draft, onChange, onAdd, onRemove, disabled, autoFocus }: Props) {
  const candidate = tagPath(draft);
  const search = candidate.toLowerCase();
  const matches = suggestions.filter((tag) => !tags.includes(tag) && tag.toLowerCase().includes(search));
  const canAdd = candidate !== "" && !tags.includes(candidate);
  const newTag = canAdd && !matches.includes(candidate) ? candidate : "";
  const items = newTag ? [...matches, newTag] : matches;

  const add = (tag: string) => {
    onAdd(tag);
    onChange("");
  };

  return (
    <div className="flex w-full min-w-0 flex-col gap-1.5">
      {tags.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {tags.map((tag) => (
            <Badge key={tag} variant="outline" className="h-auto max-w-full whitespace-normal pr-1 [overflow-wrap:anywhere]">
              {tagLabel(tag)}
              <button
                type="button"
                aria-label={`Remove tag ${tagLabel(tag)} from ${service}`}
                onClick={() => onRemove(tag)}
                disabled={disabled}
                className="shrink-0 rounded-sm p-0.5 hover:bg-foreground/10"
              >
                <X aria-hidden="true" className="size-3" />
              </button>
            </Badge>
          ))}
        </div>
      )}
      <div className="flex w-full max-w-72 items-center gap-1.5">
        <Combobox
          items={items}
          filter={null}
          value={null}
          inputValue={draft}
          disabled={disabled}
          onInputValueChange={(value, details) => {
            if (details.reason === "input-change") onChange(value);
          }}
          onValueChange={(tag) => {
            if (typeof tag === "string") add(tag);
          }}
        >
          <ComboboxInput
            aria-label={`Tag for ${service}`}
            placeholder="Find or create a tag"
            className="h-7 min-w-0 flex-1"
            autoFocus={autoFocus}
            disabled={disabled}
            onKeyDown={(event) => {
              if (event.key !== "Enter" || event.nativeEvent.isComposing || event.currentTarget.hasAttribute("aria-activedescendant")) return;
              event.preventDefault();
              if (canAdd) add(candidate);
            }}
          />
          <ComboboxContent side="top">
            <ComboboxEmpty>No other tags to suggest.</ComboboxEmpty>
            <ComboboxList>
              {(tag: string) => (
                <ComboboxItem key={tag} value={tag} className="[overflow-wrap:anywhere]">
                  {tag === newTag ? `Create “${tagLabel(tag)}”` : tagLabel(tag)}
                </ComboboxItem>
              )}
            </ComboboxList>
          </ComboboxContent>
        </Combobox>
        <Button type="button" size="icon-sm" variant="outline" disabled={disabled || !canAdd} onClick={() => add(candidate)} aria-label={`Add tag to ${service}`}>
          <Plus aria-hidden="true" />
        </Button>
      </div>
    </div>
  );
}
