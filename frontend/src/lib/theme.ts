import { useLayoutEffect, useSyncExternalStore } from "react";
import { readPreference, writePreference } from "./preferences";
import { useMediaQuery } from "./useMediaQuery";

export type ThemePreference = "system" | "light" | "dark";
type Theme = Exclude<ThemePreference, "system">;

const storageKey = "orchestrator:theme";
const systemQuery = "(prefers-color-scheme: dark)";

function savedTheme(): ThemePreference {
  const saved = readPreference(storageKey);
  return saved === "light" || saved === "dark" ? saved : "system";
}

function resolveTheme(preference: ThemePreference, systemDark: boolean): Theme {
  return preference === "system" ? (systemDark ? "dark" : "light") : preference;
}

function applyTheme(theme: Theme) {
  document.documentElement.classList.toggle("dark", theme === "dark");
}

// One preference for the whole page, so every control that shows or changes
// the theme, such as Settings and the dashboard's display mode, agrees.
let current: ThemePreference | undefined;
const listeners = new Set<() => void>();
const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => listeners.delete(listener);
};
const snapshot = () => (current ??= savedTheme());

/** Reads the saved preference and applies it, before the app mounts. */
export function initializeTheme() {
  current = savedTheme();
  applyTheme(resolveTheme(current, window.matchMedia(systemQuery).matches));
}

function selectTheme(next: ThemePreference) {
  current = next;
  writePreference(storageKey, next);
  listeners.forEach((listener) => listener());
}

export function useTheme() {
  const preference = useSyncExternalStore(subscribe, snapshot);
  const systemDark = useMediaQuery(systemQuery);
  const theme = resolveTheme(preference, systemDark);
  useLayoutEffect(() => applyTheme(theme), [theme]);
  return { theme, preference, selectTheme };
}
