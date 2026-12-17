// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { initializeTheme, useTheme } from "./theme";

const storageKey = "orchestrator:theme";

describe("app theme", () => {
  let appearance: EventTarget & { matches: boolean };
  const isDark = () => document.documentElement.classList.contains("dark");
  const setSystemDark = (dark: boolean) => {
    appearance.matches = dark;
    act(() => { appearance.dispatchEvent(new Event("change")); });
  };

  beforeEach(() => {
    appearance = Object.assign(new EventTarget(), { matches: false });
    vi.stubGlobal("matchMedia", () => appearance);
    const storage = new Map<string, string>();
    vi.stubGlobal("localStorage", {
      getItem: (key: string) => storage.get(key) ?? null,
      setItem: (key: string, value: string) => storage.set(key, value),
    });
  });
  afterEach(() => {
    document.documentElement.classList.remove("dark");
    vi.unstubAllGlobals();
  });

  it("restores a saved override before the app mounts and ignores system changes", () => {
    window.localStorage.setItem(storageKey, "dark");
    initializeTheme();
    expect(isDark()).toBe(true);

    const { result } = renderHook(useTheme);
    expect(result.current.preference).toBe("dark");
    setSystemDark(true);
    setSystemDark(false);
    expect(isDark()).toBe(true);

    act(() => result.current.selectTheme("light"));
    expect(isDark()).toBe(false);
    expect(window.localStorage.getItem(storageKey)).toBe("light");
    setSystemDark(true);
    expect(isDark()).toBe(false);
  });

  it("keeps a session override when storage is unavailable", () => {
    const denied = () => { throw new DOMException("Blocked", "SecurityError"); };
    vi.stubGlobal("localStorage", { getItem: denied, setItem: denied });
    initializeTheme();
    const { result } = renderHook(useTheme);
    expect(result.current.preference).toBe("system");
    act(() => result.current.selectTheme("dark"));
    expect(isDark()).toBe(true);
  });

  it("defaults to System and resumes following the OS after an override", () => {
    window.localStorage.setItem(storageKey, "unknown");
    setSystemDark(true);
    initializeTheme();
    expect(isDark()).toBe(true);

    const { result } = renderHook(useTheme);
    expect(result.current.preference).toBe("system");
    setSystemDark(false);
    expect(isDark()).toBe(false);

    act(() => result.current.selectTheme("dark"));
    expect(isDark()).toBe(true);
    act(() => result.current.selectTheme("system"));
    expect(window.localStorage.getItem(storageKey)).toBe("system");
    expect(isDark()).toBe(false);

    setSystemDark(true);
    expect(isDark()).toBe(true);
  });
});
