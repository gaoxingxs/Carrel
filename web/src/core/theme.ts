import { useEffect, useState } from "react";

export type ThemeMode = "system" | "light" | "dark";
export type ResolvedTheme = "light" | "dark";

const STORAGE_KEY = "carrel.theme";

function getSystemTheme(): ResolvedTheme {
  if (typeof window === "undefined") return "dark";
  return window.matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark";
}

export function loadThemeMode(): ThemeMode {
  if (typeof window === "undefined") return "system";
  try {
    const saved = window.localStorage.getItem(STORAGE_KEY);
    if (saved === "light" || saved === "dark" || saved === "system") return saved;
  } catch {
    // ignore storage errors
  }
  return "system";
}

export function resolveTheme(mode: ThemeMode): ResolvedTheme {
  return mode === "system" ? getSystemTheme() : mode;
}

export function applyTheme(mode: ThemeMode): ResolvedTheme {
  const resolved = resolveTheme(mode);
  if (typeof document !== "undefined") {
    const root = document.documentElement;
    root.classList.remove("light", "dark");
    root.classList.add(resolved);
    root.dataset.themeMode = mode;

    const color = resolved === "light" ? "#f4f4f5" : "#09090b";
    let meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]:not([media])');
    if (!meta) {
      meta = document.createElement("meta");
      meta.name = "theme-color";
      document.head.appendChild(meta);
    }
    meta.content = color;
  }
  return resolved;
}

const listeners = new Set<() => void>();
let currentMode: ThemeMode = loadThemeMode();
let currentResolved: ResolvedTheme = applyTheme(currentMode);

if (typeof window !== "undefined") {
  const mq = window.matchMedia("(prefers-color-scheme: light)");
  mq.addEventListener("change", () => {
    if (currentMode === "system") {
      currentResolved = applyTheme("system");
      listeners.forEach((fn) => fn());
    }
  });
}

export function setThemeMode(mode: ThemeMode): void {
  currentMode = mode;
  try {
    window.localStorage.setItem(STORAGE_KEY, mode);
  } catch {
    // ignore storage errors
  }
  currentResolved = applyTheme(mode);
  listeners.forEach((fn) => fn());
}

export function cycleThemeMode(): ThemeMode {
  const order: ThemeMode[] = ["system", "light", "dark"];
  const next = order[(order.indexOf(currentMode) + 1) % order.length];
  setThemeMode(next);
  return next;
}

export function useTheme(): {
  mode: ThemeMode;
  resolved: ResolvedTheme;
  setMode: (mode: ThemeMode) => void;
  cycle: () => ThemeMode;
} {
  const [, setTick] = useState(0);
  useEffect(() => {
    const onChange = () => setTick((t) => t + 1);
    listeners.add(onChange);
    return () => {
      listeners.delete(onChange);
    };
  }, []);
  return {
    mode: currentMode,
    resolved: currentResolved,
    setMode: setThemeMode,
    cycle: cycleThemeMode,
  };
}
