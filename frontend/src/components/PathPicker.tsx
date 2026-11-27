import type { MouseEvent } from "react";
import { api } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/button";

export function WorkspaceFolderPicker({ root, onSelect }: { root: string; onSelect: (path: string) => void }) {
  const { perform } = useActions();
  const label = root ? "Change folder" : "Choose folder";
  const choose = async (event: MouseEvent<HTMLButtonElement>) => {
    const trigger = event.currentTarget;
    const picked = api.pickFolder();
    if (await perform(picked)) {
      const path = await picked;
      if (path && trigger.isConnected) onSelect(path);
    }
  };
  return <Button type="button" variant={root ? "outline" : "default"} onClick={choose}>{label}</Button>;
}

export function ComposeFilePicker({ hasFiles, onSelect, onError }: {
  hasFiles: boolean; onSelect: (files: string[]) => void; onError: (message: string) => void;
}) {
  const choose = () => api.pickComposeFiles().then(onSelect, (failure: unknown) => onError(errorMessage(failure)));
  return <Button type="button" variant="outline" size="sm" onClick={choose}>{hasFiles ? "Add files" : "Choose files"}</Button>;
}
