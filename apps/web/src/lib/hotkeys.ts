"use client";

/**
 * 全局快捷键注册器。
 * 说明：浏览器对非美式键盘的 event.key 可能产生不同的物理字符，
 * 这里统一按 event.code（物理按键）匹配字母与数字，修饰键走 event。
 */

export type HotkeyHandler = (e: KeyboardEvent) => void;

export type HotkeyMatch = {
  /** 物理按键 code，如 "KeyK"、"Delete"、"Escape"、"ArrowLeft"。 */
  code: string;
  /** 是否要求 Ctrl（Windows / Linux）或 ⌘（macOS）。 */
  meta?: boolean;
  /** 是否要求 Shift。 */
  shift?: boolean;
  /** 是否要求 Alt / Option。 */
  alt?: boolean;
};

export type HotkeyOptions = HotkeyMatch & {
  /** 输入框 / 文本域内是否仍然触发（默认 false）。 */
  allowInInput?: boolean;
  /** 阻止默认行为（默认 true）。 */
  preventDefault?: boolean;
};

type RegisteredHotkey = {
  match: HotkeyMatch;
  handler: HotkeyHandler;
  allowInInput: boolean;
  preventDefault: boolean;
};

const registry = new Map<string, RegisteredHotkey>();

function isTextInput(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  return (
    tag === "INPUT" ||
    tag === "TEXTAREA" ||
    tag === "SELECT" ||
    target.isContentEditable
  );
}

function eventMatches(e: KeyboardEvent, match: HotkeyMatch): boolean {
  if (e.code !== match.code) return false;
  const metaOrCtrl = e.metaKey || e.ctrlKey;
  if (match.meta && !metaOrCtrl) return false;
  if (!match.meta && metaOrCtrl) return false;
  if ((match.shift ?? false) !== e.shiftKey) return false;
  if ((match.alt ?? false) !== e.altKey) return false;
  return true;
}

function onKeyDown(e: KeyboardEvent) {
  for (const entry of registry.values()) {
    if (!entry.match) continue;
    if (!entry.allowInInput && isTextInput(e.target)) continue;
    if (!eventMatches(e, entry.match)) continue;
    if (entry.preventDefault) e.preventDefault();
    entry.handler(e);
    return;
  }
}

let listenerAttached = false;

function ensureListener() {
  if (listenerAttached || typeof window === "undefined") return;
  window.addEventListener("keydown", onKeyDown);
  listenerAttached = true;
}

/** 注册全局快捷键，返回取消函数（配合 useEffect 清理）。 */
export function registerHotkey(
  id: string,
  options: HotkeyOptions,
  handler: HotkeyHandler,
): () => void {
  ensureListener();
  registry.set(id, {
    match: {
      code: options.code,
      meta: options.meta,
      shift: options.shift,
      alt: options.alt,
    },
    handler,
    allowInInput: options.allowInInput ?? false,
    preventDefault: options.preventDefault ?? true,
  });
  return () => {
    registry.delete(id);
  };
}

export function isModKey(e: KeyboardEvent): boolean {
  return e.metaKey || e.ctrlKey;
}
