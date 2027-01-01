
import { Loader2, Search } from "lucide-react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { EmptyState } from "@/components/ui/empty-state";
import { ErrorState } from "@/components/ui/error-state";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { TableSkeleton } from "@/components/ui/skeleton";
import { Button } from "@/components/ui/button";
import * as api from "@/lib/api/client";
import { formatDateTime } from "@/lib/format";
import { t, type MessageKey } from "@/lib/i18n/messages";

const ACTION_PRESETS = [
  "auth.login",
  "auth.login_failed",
  "auth.logout",
  "auth.sso_login",
  "auth.sso_register",
  "image.upload",
  "image.upload_dedup",
  "image.rejected_mime",
  "image.rejected_pixels",
  "image.rejected_quota",
  "image.trashed",
  "image.restored",
  "image.purged",
  "album.updated",
  "album.deleted",
  "share.unlocked",
  "policy.created",
  "policy.updated",
  "settings.updated",
  "sso.config_updated",
  "user.updated",
  "group.created",
  "group.updated",
  "group.deleted",
] as const;

const authTypeLabel: Record<string, MessageKey> = {
  session: "admin.authSession",
  api_token: "admin.authApiToken",
  anonymous: "admin.authAnonymous",
};

/**
 * 审计日志：按动作 / 操作者 / 日期区间筛选。
 */
export default function AdminAuditLogsPage() {
  const [action, setAction] = useState("all");
  const [actorId, setActorId] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");

  // 防抖筛选。
  const [debouncedActor, setDebouncedActor] = useState("");
  useEffect(() => {
    const id = setTimeout(() => setDebouncedActor(actorId.trim()), 300);
    return () => clearTimeout(id);
  }, [actorId]);

  const logsQuery = useInfiniteQuery({
    queryKey: [
      "admin-audit-logs",
      { action, actorId: debouncedActor, from, to },
    ],
    queryFn: ({ pageParam }) =>
      api.listAuditLogs({
        action: action !== "all" ? action : undefined,
        actor_id: debouncedActor || undefined,
        from: from ? new Date(`${from}T00:00:00`).toISOString() : undefined,
        to: to ? new Date(`${to}T23:59:59`).toISOString() : undefined,
        limit: 50,
        cursor: pageParam,
      }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.meta?.next_cursor ?? undefined,
  });

  const logs = (logsQuery.data?.pages ?? []).flatMap(
    (page) => page.data ?? [],
  );

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      <h1 className="text-xl font-semibold text-fg">{t("admin.auditTitle")}</h1>

      {/* 筛选条。 */}
      <div className="flex flex-wrap items-center gap-2">
        <Select value={action} onValueChange={setAction}>
          <SelectTrigger className="w-48" aria-label={t("admin.auditFilterAction")}>
            <SelectValue placeholder={t("admin.auditFilterAction")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">
              {t("admin.auditFilterAction")} · {t("common.all")}
            </SelectItem>
            {ACTION_PRESETS.map((a) => (
              <SelectItem key={a} value={a}>
                {a}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <div className="relative w-full sm:w-56">
          <Search
            size={16}
            strokeWidth={1.65}
            className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-fg-secondary"
          />
          <Input
            value={actorId}
            onChange={(e) => setActorId(e.target.value)}
            placeholder="Actor ID"
            className="pl-8 font-mono text-sm"
          />
        </div>

        <div className="flex items-center gap-1.5">
          <label className="text-xs text-fg-secondary" htmlFor="audit-from">
            {t("admin.auditFrom")}
          </label>
          <Input
            id="audit-from"
            type="date"
            value={from}
            onChange={(e) => setFrom(e.target.value)}
            className="w-36"
          />
        </div>
        <div className="flex items-center gap-1.5">
          <label className="text-xs text-fg-secondary" htmlFor="audit-to">
            {t("admin.auditTo")}
          </label>
          <Input
            id="audit-to"
            type="date"
            value={to}
            onChange={(e) => setTo(e.target.value)}
            className="w-36"
          />
        </div>

        {logsQuery.isFetching && (
          <Loader2
            size={16}
            strokeWidth={1.65}
            className="animate-spin text-fg-secondary"
          />
        )}
      </div>

      {logsQuery.isPending ? (
        <TableSkeleton rows={8} cols={4} />
      ) : logsQuery.isError ? (
        <ErrorState
          error={logsQuery.error}
          onRetry={() => void logsQuery.refetch()}
        />
      ) : logs.length === 0 ? (
        <EmptyState icon={Search} title={t("admin.auditEmpty")} />
      ) : (
        <div className="overflow-x-auto rounded-md border border-border bg-surface">
          <table className="w-full min-w-160 text-base">
            <thead>
              <tr className="border-b border-border text-left text-xs text-fg-secondary">
                <th className="px-3 py-2 font-medium">{t("common.time")}</th>
                <th className="px-3 py-2 font-medium">{t("admin.auditAction")}</th>
                <th className="px-3 py-2 font-medium">{t("admin.auditActor")}</th>
                <th className="px-3 py-2 font-medium">{t("admin.auditAuthType")}</th>
                <th className="px-3 py-2 font-medium">{t("admin.auditTarget")}</th>
                <th className="px-3 py-2 font-medium">{t("admin.auditIp")}</th>
              </tr>
            </thead>
            <tbody>
              {logs.map((log) => (
                <tr
                  key={log.id}
                  className="border-b border-border/60 last:border-b-0"
                >
                  <td className="whitespace-nowrap px-3 py-2 font-mono text-xs text-fg-secondary">
                    {formatDateTime(log.created_at)}
                  </td>
                  <td className="whitespace-nowrap px-3 py-2">
                    <code className="rounded-[3px] border border-border bg-surface-subtle px-1.5 py-0.5 font-mono text-xs text-fg">
                      {log.action}
                    </code>
                  </td>
                  <td className="max-w-40 truncate px-3 py-2 text-sm text-fg">
                    {log.actor_username ?? log.actor_id ?? "—"}
                  </td>
                  <td className="whitespace-nowrap px-3 py-2 text-sm text-fg-secondary">
                    {t(authTypeLabel[log.actor_auth_type] ?? "admin.authAnonymous")}
                  </td>
                  <td className="max-w-40 truncate px-3 py-2 font-mono text-xs text-fg-secondary">
                    {log.target_type
                      ? `${log.target_type}:${log.target_id ?? ""}`
                      : "—"}
                  </td>
                  <td className="whitespace-nowrap px-3 py-2 font-mono text-xs text-fg-secondary">
                    {log.ip_address ?? "—"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {logs.length > 0 && logsQuery.hasNextPage && (
        <div className="flex justify-center">
          <Button
            variant="secondary"
            onClick={() => void logsQuery.fetchNextPage()}
            disabled={logsQuery.isFetchingNextPage}
          >
            {logsQuery.isFetchingNextPage
              ? t("common.loading")
              : t("gallery.loadMore")}
          </Button>
        </div>
      )}
    </div>
  );
}
