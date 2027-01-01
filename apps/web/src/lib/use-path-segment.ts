"use client";

import { usePathname } from "next/navigation";
import { useSyncExternalStore } from "react";
import { parseSegment } from "./path-segment";

function subscribe(): () => void {
  // Navigation updates are delivered by usePathname; this subscription is
  // only required to give useSyncExternalStore its stable shape.
  return () => undefined;
}

/**
 * 读取 `/parent/<segment>` 中的 `<segment>`（如 /image/abc → "abc"）。
 *
 * 以 next/navigation 的 usePathname() 为快照来源：Next App Router 客户端
 * 导航（router.push / pushState）会更新 pathname，因此 /image/a → /image/b
 * 这类同模板动态路由切换也会立即刷新；同时用 useSyncExternalStore 的
 * 服务端快照 "" 保持静态导出预渲染与 hydration 兼容。
 *
 * 因此调用方必须以 `enabled: segment !== ""` 或等价方式 gate 住数据请求。
 */
export function usePathSegment(parent: string): string {
  const pathname = usePathname();
  return useSyncExternalStore(
    subscribe,
    () =>
      parseSegment(
        parent,
        pathname || (typeof window !== "undefined" ? window.location.pathname : ""),
      ),
    () => "",
  );
}
