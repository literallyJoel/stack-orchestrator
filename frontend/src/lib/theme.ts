import { useLayoutEffect, useState } from "react";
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

export function initializeTheme() {
  applyTheme(resolveTheme(savedTheme(), window.matchMedia(systemQuery).matches));
}

export function useTheme() {
  const [preference, setPreference] = useState(savedTheme);
  const systemDark = useMediaQuery(systemQuery);
  const theme = resolveTheme(preference, systemDark);
  useLayoutEffect(() => applyTheme(theme), [theme]);

  const selectTheme = (next: ThemePreference) => {
    setPreference(next);
    writePreference(storageKey, next);
  };

  return { theme, preference, selectTheme };
}
