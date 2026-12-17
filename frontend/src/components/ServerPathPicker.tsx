import { useContext, useId, useState, type MouseEvent } from "react";
import { ArrowUp, Folder, FileText } from "lucide-react";
import { api, connectionApi } from "@/lib/api";
import { useAsync } from "@/lib/useAsync";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ServerContext } from "@/lib/serverConnection";
import { useActions } from "@/lib/actions";
import { errorMessage } from "@/lib/format";

export function WorkspaceFolderPicker({ root, onSelect }: { root: string; onSelect: (path: string) => void }) {
  const { local } = useContext(ServerContext);
  const { perform } = useActions();
  const label = root ? "Change folder" : "Choose folder";
  if (!local) return <ServerPathPicker folder label={label} onSelect={onSelect} />;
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
  const { local } = useContext(ServerContext);
  if (!local) return <ServerPathPicker label="Add file" onSelect={(file) => onSelect([file])} />;
  const choose = () => api.pickComposeFiles().then(onSelect, (failure: unknown) => onError(errorMessage(failure)));
  return <Button type="button" variant="outline" size="sm" onClick={choose}>{hasFiles ? "Add files" : "Choose files"}</Button>;
}

type Props = {
  folder?: boolean;
  label: string;
  onSelect: (path: string) => void;
};

export function ServerPathPicker({ folder = false, label, onSelect }: Props) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button type="button" variant="outline" size="sm" />}>{label}</DialogTrigger>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{folder ? "Choose a workspace folder on the server" : "Choose a Compose file on the server"}</DialogTitle>
        </DialogHeader>
        {open && <Browser folder={folder} onSelect={(path) => {
          onSelect(path);
          setOpen(false);
        }} />}
      </DialogContent>
    </Dialog>
  );
}

function Browser({ folder, onSelect }: { folder: boolean; onSelect: (path: string) => void }) {
  const id = useId();
  const [path, setPath] = useState("");
  const [address, setAddress] = useState<string>();
  const listing = useAsync(() => connectionApi.listFiles(path), path);
  const opened = listing.loading ? path : listing.data?.path ?? path;
  const input = address ?? opened;
  const editing = input !== opened;
  const current = listing.loading || editing ? undefined : listing.data;
  const go = (target: string) => {
    setAddress(undefined);
    if (target === path) listing.reload();
    else setPath(target);
  };
  const entries = current?.entries.filter((entry) => entry.dir || (!folder && /\.(ya?ml|json)$/i.test(entry.name))) ?? [];
  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>Folder path</Label>
      <div className="flex items-center gap-2">
        <Input id={id} className="min-w-0 font-mono" value={input}
          onChange={(e) => setAddress(e.target.value)} onKeyDown={(event) => {
            if (event.key === "Enter") {
              event.preventDefault();
              go(input.trim());
            }
          }} />
        <Button type="button" variant="outline" onClick={() => go(input.trim())}>Go</Button>
        <Button type="button" variant="outline" size="icon" aria-label="Parent folder"
          disabled={!current?.parent} onClick={() => current?.parent && go(current.parent)}>
          <ArrowUp aria-hidden="true" />
        </Button>
      </div>
      {editing && <p role="status" className="text-sm text-muted-foreground">Press Enter or choose Go to open this folder.</p>}
      {!editing && listing.error && <p role="alert" className="text-destructive">{listing.error}</p>}
      {!editing && listing.loading && <p role="status">Loading folder…</p>}
      {current && (
        <>
          <ul className="max-h-60 overflow-auto rounded-md border p-1">
            {entries.length === 0 && <li className="p-2 text-muted-foreground">No matching entries</li>}
            {entries.map((entry) => {
              const child = current.path.replace(/\/$/, "") + "/" + entry.name;
              const Icon = entry.dir ? Folder : FileText;
              return (
                <li key={entry.name}>
                  <Button type="button" variant="ghost" className="w-full justify-start"
                    onClick={() => entry.dir ? go(child) : onSelect(child)}>
                    <Icon aria-hidden="true" /><span className="truncate">{entry.name}</span>
                  </Button>
                </li>
              );
            })}
          </ul>
          {folder && <Button type="button" className="justify-self-end" onClick={() => onSelect(current.path)}>Use this folder</Button>}
        </>
      )}
    </div>
  );
}
