import { useRef, useState } from "react";
import { errorMessage } from "./format";
import { useActions } from "./actions";
import { useAsync } from "./useAsync";

export function useSettingsChange<T>(load: () => Promise<T>) {
  const view = useAsync(load);
  const { onChanged } = useActions();
  const writing = useRef(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const change = async (write: () => Promise<unknown>) => {
    if (writing.current || view.loading) return;
    writing.current = true;
    setSaving(true);
    setError(null);
    try {
      await write();
      view.reload();
      onChanged();
    } catch (failure) {
      setError(errorMessage(failure));
    } finally {
      writing.current = false;
      setSaving(false);
    }
  };
  return { view, change, busy: saving || view.loading, error };
}
