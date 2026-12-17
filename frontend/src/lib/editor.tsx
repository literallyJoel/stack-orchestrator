import { createContext, useCallback, useContext, useEffect, useState, type ComponentProps, type ReactNode } from "react";
import { openURL } from "@/lib/host";
import { Download, LoaderCircle } from "lucide-react";
import { useActions } from "@/lib/actions";
import { api, type EditorChoice, type EditorInfo } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";

type EditorContextValue = {
  /** The editor's name, for button labels. */
  name: string;
  choice: EditorChoice | null;
  workspaceRoot?: string;
  /** Whether the connected server's folders can open in the editor; Open in editor is off when not. */
  available: boolean;
  /** Opens a folder in the chosen editor, or explains how to get it. */
  open: (path: string) => Promise<void>;
  choose: (id: string) => Promise<void>;
};

const fallback: EditorContextValue = {
  name: "editor",
  choice: null,
  available: true,
  open: (path) => api.openInEditor(path),
  choose: (id) => api.setEditor(id),
};

const EditorContext = createContext<EditorContextValue>(fallback);

/** The editor that Open in editor uses on this computer. */
export function useEditor(): EditorContextValue {
  return useContext(EditorContext);
}

export function EditorProvider({ workspaceRoot, children }: { workspaceRoot?: string; children: ReactNode }) {
  const [choice, setChoice] = useState<EditorChoice | null>(null);
  const [pending, setPending] = useState<{ path: string; editor: EditorInfo } | null>(null);

  const refresh = useCallback(async () => {
    const latest = await api.editor();
    setChoice(latest);
    return latest;
  }, []);
  useEffect(() => {
    refresh().catch(() => undefined);
  }, [refresh]);

  const open = useCallback(async (path: string) => {
    // Look again, in case the editor was installed or removed since.
    const { selected } = await refresh();
    if (!selected.installed) {
      setPending({ path, editor: selected });
      return;
    }
    await api.openInEditor(path);
  }, [refresh]);

  const choose = useCallback(async (id: string) => {
    await api.setEditor(id);
    await refresh();
  }, [refresh]);

  const value = { name: choice?.selected.name ?? "editor", choice, workspaceRoot, available: choice?.available ?? true, open, choose };
  return (
    <EditorContext.Provider value={value}>
      {children}
      {pending && (
        <MissingEditorDialog
          editor={pending.editor}
          others={choice?.editors.filter((e) => e.installed && e.id !== pending.editor.id) ?? []}
          onClose={() => setPending(null)}
          onUse={async (id) => {
            await choose(id);
            await api.openInEditor(pending.path);
            setPending((current) => current === pending ? null : current);
          }}
        />
      )}
    </EditorContext.Provider>
  );
}

type EditorButtonProps = Omit<ComponentProps<typeof Button>, "onClick"> & {
  path: string;
  onOpenError?: (message: string | null) => void;
};

function useEditorLaunch(onError?: EditorButtonProps["onOpenError"]) {
  const { perform } = useActions();
  const [opening, setOpening] = useState(false);
  const launch = async (request: () => Promise<void>) => {
    setOpening(true);
    onError?.(null);
    try {
      if (onError) await request().catch((e: unknown) => onError(errorMessage(e)));
      else await perform(request());
    } finally {
      setOpening(false);
    }
  };
  return { opening, launch };
}

function LaunchLabel({ opening, children }: { opening: boolean; children: ReactNode }) {
  return (
    <span className="relative inline-flex items-center justify-center">
      <span className={`inline-flex items-center gap-1 ${opening ? "opacity-0" : ""}`}>{children}</span>
      {opening && <LoaderCircle className="absolute animate-spin" aria-hidden="true" />}
    </span>
  );
}

export function EditorButton({ path, title, disabled, onOpenError, children, ...props }: EditorButtonProps) {
  const { available, workspaceRoot, open } = useEditor();
  const { opening, launch } = useEditorLaunch(onOpenError);
  // Git also lists linked worktrees outside the workspace. EditorPath only accepts paths inside it.
  const outside = workspaceRoot && path !== workspaceRoot && !path.startsWith(workspaceRoot.replace(/\/+$/, "") + "/");
  const reason = outside ? "This worktree is outside the workspace" : !available ? "This connection can’t open an editor" : undefined;

  return (
    <span title={reason ?? title}>
      <Button {...props} disabled={disabled || !!reason || opening} aria-description={reason} aria-busy={opening}
        onClick={() => void launch(() => open(path))}>
        <LaunchLabel opening={opening}>{children}</LaunchLabel>
      </Button>
    </span>
  );
}

function MissingEditorDialog({ editor, others, onClose, onUse }: {
  editor: EditorInfo;
  others: EditorInfo[];
  onClose: () => void;
  onUse: (id: string) => Promise<void>;
}) {
  const [error, setError] = useState<string | null>(null);
  const { opening, launch } = useEditorLaunch(setError);
  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{editor.name} isn’t installed</DialogTitle>
          <DialogDescription>
            Install {editor.name} on this computer, then try again.
            {others.length > 0 && " Or choose a new default editor and open this folder."}
          </DialogDescription>
        </DialogHeader>
        {error && <p role="alert" className="max-h-36 overflow-y-auto text-destructive">{error}</p>}
        <DialogFooter>
          {others.map((other) => (
            <Button key={other.id} variant="outline" disabled={opening} aria-busy={opening} onClick={() => void launch(() => onUse(other.id))}>
              <LaunchLabel opening={opening}>Use {other.name}</LaunchLabel>
            </Button>
          ))}
          <Button disabled={opening} onClick={() => void openURL(editor.downloadUrl)}>
            <Download aria-hidden="true" />Download {editor.name}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
