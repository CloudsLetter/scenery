"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { useCallback } from "react";
import * as api from "./client";
import { ApiError } from "./errors";
import type { schemas } from "./client";

export type CurrentUser = schemas["User"];

/** 受保护的工作台/管理端路径（与 client.ts 的 401 跳转范围一致）。 */
export function isProtectedPathname(pathname: string | null | undefined): boolean {
  if (!pathname) return false;
  return (
    pathname.startsWith("/gallery") ||
    pathname.startsWith("/image/") ||
    pathname.startsWith("/albums") ||
    pathname.startsWith("/trash") ||
    pathname.startsWith("/tokens") ||
    pathname.startsWith("/settings") ||
    pathname.startsWith("/admin")
  );
}

/**
 * 当前会话（GET /auth/me，TanStack Query）。
 * 401（未登录）不触发错误重定向，由各布局决定去留。
 * 公开页可传 enabled:false 避免无意义请求，也避免把 401 写入共享缓存。
 */
export function useSession(options?: { enabled?: boolean }) {
  const router = useRouter();
  const queryClient = useQueryClient();

  const query = useQuery({
    queryKey: ["session"],
    queryFn: () => api.me(),
    enabled: options?.enabled ?? true,
    retry: false,
    staleTime: 30_000,
  });

  const logout = useCallback(async () => {
    try {
      await api.logout();
    } catch {
      // 会话可能已过期，忽略。
    }
    api.clearCsrfToken();
    queryClient.setQueryData(["session"], () => null);
    queryClient.removeQueries({ queryKey: ["session"] });
    router.push("/login");
    router.refresh();
  }, [queryClient, router]);

  const isAdmin = query.data?.role === "admin";

  return { ...query, user: query.data, isAdmin, logout };
}

export function isUnauthorized(err: unknown): err is ApiError {
  return err instanceof ApiError && err.status === 401;
}
