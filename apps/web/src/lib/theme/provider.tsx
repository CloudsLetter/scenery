"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  useSyncExternalStore,
} from "react";
import { THEME_STORAGE_KEY } from "./theme-script";

export type ThemePreference = "light" | "dark" | "system";

type ThemeContextValue = {
  /** 用户持久化的偏好。 */
  preference: ThemePreference;
  /** 当前实际生效的主题（system 已解析）。 */
  resolved: "light" | "dark";
  setPreference: (pref: ThemePreference) => void;
  /** 在浅色 / 深色之间直接轮换（命令面板用）。 */
  toggle: () => void;
};

const ThemeContext = createContext<ThemeContextValue | null>(null);

function systemPrefersDark(): boolean {
  return (
    typeof window !== "undefined" &&
    window.matchMedia("(prefers-color-scheme: dark)").matches
  );
}

function readStoredPreference(): ThemePreference {
  if (typeof window === "undefined") return "system";
  try {
    const raw = localStorage.getItem(THEME_STORAGE_KEY);
    return raw === "light" || raw === "dark" || raw === "system" ? raw : "system";
  } catch {
    return "system";
  }
}

function resolve(pref: ThemePreference): "light" | "dark" {
  return pref === "system" ? (systemPrefersDark() ? "dark" : "light") : pref;
}

function applyTheme(resolved: "light" | "dark") {
  const el = document.documentElement;
  el.classList.toggle("dark", resolved === "dark");
  el.style.colorScheme = resolved;
}

/**
 * 水合安全标记：SSR / 水合首帧恒为 false，水合完成后翻 true。
 * 依赖 localStorage / matchMedia 的 UI 渲染必须以它为闸门，
 * 避免水合不匹配（useSyncExternalStore 标准模式，无 effect setState）。
 */
export function useHydrated(): boolean {
  return useSyncExternalStore(
    () => () => {},
    () => true,
    () => false,
  );
}

export function ThemeProvider({ children }: { children: React.ReactNode }) {
  // 防闪烁内联脚本已先行设置 <html> 类；这里在水合完成后从
  // localStorage / matchMedia 对齐一次（渲染期状态调整，无 effect
  // setState）。SSR 与水合首帧渲染中性初始值；依赖主题状态的 UI
  // 一律以 useHydrated 为闸门，因此不产生水合差异。
  const [preference, setPreferenceState] = useState<ThemePreference>("system");
  const [resolved, setResolved] = useState<"light" | "dark">("light");
  const [synced, setSynced] = useState(false);
  const hydrated = useHydrated();

  if (hydrated && !synced) {
    const stored = readStoredPreference();
    setSynced(true);
    setPreferenceState(stored);
    setResolved(resolve(stored));
  }

  // 跟随系统：订阅系统主题变化（setState 仅出现在订阅回调内；
  // 初始值已由上面的水合同步对齐 matchMedia）。
  useEffect(() => {
    if (preference !== "system") return;
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = () => {
      const next = mq.matches ? "dark" : "light";
      setResolved(next);
      applyTheme(next);
    };
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [preference]);

  const setPreference = useCallback((pref: ThemePreference) => {
    setPreferenceState(pref);
    try {
      localStorage.setItem(THEME_STORAGE_KEY, pref);
    } catch {
      // 私密模式下忽略持久化失败。
    }
    const next = resolve(pref);
    setResolved(next);
    applyTheme(next);
  }, []);

  const toggle = useCallback(() => {
    setPreference(resolved === "dark" ? "light" : "dark");
  }, [resolved, setPreference]);

  const value = useMemo(
    () => ({ preference, resolved, setPreference, toggle }),
    [preference, resolved, setPreference, toggle],
  );

  return (
    <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
  );
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) throw new Error("useTheme must be used within ThemeProvider");
  return ctx;
}
