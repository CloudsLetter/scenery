"use client";

import { useSyncExternalStore } from "react";

/** 从 pathname 中解析 `/parent/<segment>` 的 segment，缺失时返回 ""。 */
function parseSegment(parent: string, pathname: string): string {
  const parts = pathname.split("/").filter(Boolean);
  const index = parts.indexOf(parent);
  const raw = index >= 0 ? parts[index + 1] : undefined;
  if (!raw) return "";
  try {
    return decodeURIComponent(raw);
  } catch {
    // 非法百分号编码（如 /image/%zz）：按原样使用。
    return raw;
  }
}

function subscribe(onStoreChange: () => void): () => void {
  window.addEventListener("popstate", onStoreChange);
  return () => window.removeEventListener("popstate", onStoreChange);
}

/**
 * 读取 `/parent/<segment>` 中的 `<segment>`（如 /image/abc → "abc"）。
 *
 * `output: "export"` 无法为任意 id 预渲染页面，动态详情路由只导出一份 shell，
 * 真实参数只能在浏览器里从 location 解析。外部存储模式让预渲染（服务端快照
 * ""）与挂载后的客户端取值之间由 React 平滑切换，不产生 hydration 不匹配。
 * 因此调用方必须以 `enabled: segment !== ""` 或等价方式 gate 住数据请求。
 */
export function usePathSegment(parent: string): string {
  return useSyncExternalStore(
    subscribe,
    () => parseSegment(parent, window.location.pathname),
    () => "",
  );
}
