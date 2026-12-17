import { useSyncExternalStore, type ReactNode } from "react";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { PluginScope } from "./Slot";

type Open = {
  id: number;
  plugin?: string;
  title: string;
  description?: string;
  content: ReactNode;
  close: () => void;
};

let dialogs: Open[] = [];
let lastId = 0;
const listeners = new Set<() => void>();

function update(next: Open[]) {
  dialogs = next;
  listeners.forEach((listener) => listener());
}

// The plugin whose chunk is on the stack, from its URL: a dialog renders
// outside the plugin's placements, so it needs its own data-plugin container
// for the plugin's scoped styles to apply.
function callingPlugin() {
  return /\/plugins\/([^/]+)\/[^/]+\/[^/]+\.js\b/.exec(new Error().stack ?? "")?.[1];
}

/** The SDK's openDialog: PluginDialogs draws it until it closes. */
export function openDialog<R>(
  render: (close: (result?: R) => void) => ReactNode,
  options: { title: string; description?: string },
): Promise<R | undefined> {
  const plugin = callingPlugin();
  return new Promise((resolve) => {
    const id = ++lastId;
    const close = (result?: R) => {
      update(dialogs.filter((d) => d.id !== id));
      resolve(result);
    };
    update([...dialogs, { id, plugin, ...options, content: render(close), close: () => close() }]);
  });
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

/** Draws the dialogs plugins open, through the app's portal. */
export function PluginDialogs() {
  const open = useSyncExternalStore(subscribe, () => dialogs);
  return open.map((dialog) => (
    <Dialog key={dialog.id} open onOpenChange={(isOpen) => !isOpen && dialog.close()}>
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{dialog.title}</DialogTitle>
          {dialog.description && <DialogDescription>{dialog.description}</DialogDescription>}
        </DialogHeader>
        <PluginScope plugin={dialog.plugin} label={dialog.title}>{dialog.content}</PluginScope>
      </DialogContent>
    </Dialog>
  ));
}
