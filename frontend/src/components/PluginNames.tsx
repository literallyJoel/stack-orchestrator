import { createContext, useContext } from "react";

export const PluginNames = createContext<Record<string, string>>({});

/** "Needs <plugins>", using the server's installed or catalogue names. */
export function NeedsNote({ plugins, reason }: { plugins: string[]; reason?: string }) {
  const names = useContext(PluginNames);
  return <span>Needs {plugins.map((id) => names[id] ?? id).join(" and ")}{reason && ` (${reason})`}</span>;
}
