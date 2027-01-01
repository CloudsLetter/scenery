"use client";

import { useRouter } from "next/navigation";
import { useEffect } from "react";
import { WorkspaceShell } from "@/components/workspace/shell";
import { isUnauthorized, useSession } from "@/lib/api/use-session";
import { t } from "@/lib/i18n/messages";

/**
 * 管理端布局：复用工作台骨架，非 admin 角色回退图库。
 */
export default function AdminLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  const { isLoading, isFetching, isError, error, user, isAdmin } = useSession();
  const router = useRouter();

  const authLost = isError && !isFetching && isUnauthorized(error);

  useEffect(() => {
    if (!isLoading && !authLost && user && !isAdmin) {
      router.replace("/gallery");
    }
  }, [isLoading, authLost, user, isAdmin, router]);

  if (isLoading || authLost || !user || !isAdmin) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-bg">
        <p className="text-sm text-fg-secondary">{t("state.loading")}</p>
      </div>
    );
  }

  return <WorkspaceShell>{children}</WorkspaceShell>;
}
