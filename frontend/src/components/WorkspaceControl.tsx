import { api } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { WorkspaceFolderPicker } from "./ServerPathPicker";

type Props = {
  root: string;
};

export function WorkspaceControl({ root }: Props) {
  const { perform, onChanged } = useActions();
  const useFolder = async (path: string) => {
    if (path && (await perform(api.setWorkspaceRoot(path)))) onChanged();
  };
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-3">
      <WorkspaceFolderPicker root={root} onSelect={useFolder} />
      {root && (
        <code className="min-w-0 truncate font-mono text-xs text-muted-foreground" title={root}>
          {root}
        </code>
      )}
    </div>
  );
}
