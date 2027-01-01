
import { Loader2, Search } from "lucide-react";
import { useInfiniteQuery, useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { ByteSizeField } from "@/components/ui/byte-size-field";
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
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
import { Switch } from "@/components/ui/switch";
import { toastError, toastSuccess } from "@/components/ui/toast";
import * as api from "@/lib/api/client";
import {
  byteSizeToBytes,
  bytesToByteSize,
  type ByteSizeValue,
} from "@/lib/byte-size";
import { formatBytes, formatRelativeTime } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import { queryClient } from "@/lib/query-client";
import type { schemas } from "@/lib/api/client";

type AdminUser = schemas["AdminUser"] & { last_login_at?: string | null };
type Group = schemas["Group"];

/** 配额上限（1 PiB），避免超出安全整数或明显异常的值。 */
const MAX_QUOTA_BYTES = 1024 ** 5;

function invalidateUsers() {
  void queryClient.invalidateQueries({ queryKey: ["admin-users"] });
  void queryClient.invalidateQueries({ queryKey: ["session"] });
}

function QuotaDialog({
  user,
  onClose,
}: {
  user: AdminUser;
  onClose: () => void;
}) {
  const [unlimited, setUnlimited] = useState(user.quota_bytes < 0);
  const [size, setSize] = useState<ByteSizeValue>(() =>
    user.quota_bytes < 0
      ? { amount: "", unit: "GB" }
      : bytesToByteSize(user.quota_bytes),
  );

  const parsedBytes = unlimited ? -1 : byteSizeToBytes(size);
  const error = unlimited
    ? undefined
    : parsedBytes == null
      ? t("admin.byteSizeInvalid")
      : parsedBytes > MAX_QUOTA_BYTES
        ? t("admin.usersQuotaTooLarge")
        : undefined;
  const quotaBytes = unlimited ? -1 : byteSizeToBytes(size);
  const previewTotal = unlimited
    ? t("common.unlimited")
    : parsedBytes != null
      ? formatBytes(parsedBytes)
      : "—";

  const save = useMutation({
    mutationFn: () =>
      api.updateUser(user.id, { quota_bytes: quotaBytes ?? user.quota_bytes }),
    onSuccess: () => {
      invalidateUsers();
      toastSuccess(t("admin.usersSaved"));
      onClose();
    },
    onError: (err) => toastError(err),
  });

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-sm">
        <DialogHeader>
          <DialogTitle>
            {t("admin.usersQuotaEdit")} · {user.username}
          </DialogTitle>
        </DialogHeader>
        <DialogBody className="flex flex-col gap-3">
          <div className="flex flex-col gap-1.5">
            <label htmlFor="quota-input" className="text-sm font-medium text-fg">
              {t("admin.usersQuotaLabel")}
            </label>
            <ByteSizeField
              id="quota-input"
              value={size}
              onChange={setSize}
              unitLabel={t("admin.byteSizeUnit")}
              placeholder={t("admin.usersQuotaPlaceholder")}
              disabled={unlimited}
              invalid={Boolean(error)}
              error={error}
              autoFocus={!unlimited}
            />
          </div>
          <p className="text-xs text-fg-secondary">
            {t("settings.quotaUsed", {
              used: formatBytes(user.used_bytes),
              total: previewTotal,
            })}
          </p>
          <label className="flex items-center justify-between gap-2 rounded-sm border border-border px-2.5 py-2 text-sm text-fg">
            {t("admin.usersQuotaUnlimited")}
            <Switch checked={unlimited} onCheckedChange={setUnlimited} />
          </label>
        </DialogBody>
        <DialogFooter>
          <Button variant="secondary" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button
            variant="primary"
            disabled={save.isPending || !quotaBytes || Boolean(error)}
            onClick={() => save.mutate()}
          >
            {save.isPending && (
              <Loader2 size={16} strokeWidth={1.65} className="animate-spin" />
            )}
            {t("common.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function GroupAssignDialog({
  user,
  groups,
  onClose,
}: {
  user: AdminUser;
  groups: Group[];
  onClose: () => void;
}) {
  const [selected, setSelected] = useState<string[]>(user.group_ids ?? []);

  const save = useMutation({
    mutationFn: () => api.updateUser(user.id, { group_ids: selected }),
    onSuccess: () => {
      invalidateUsers();
      toastSuccess(t("admin.usersGroupsSaved"));
      onClose();
    },
    onError: (err) => toastError(err),
  });

  const toggle = (id: string, checked: boolean) => {
    setSelected((prev) =>
      checked ? [...prev, id] : prev.filter((gid) => gid !== id),
    );
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-sm">
        <DialogHeader>
          <DialogTitle>
            {t("admin.usersGroupsDialogTitle", { name: user.username })}
          </DialogTitle>
        </DialogHeader>
        <DialogBody className="flex flex-col gap-2">
          {groups.length === 0 ? (
            <p className="text-sm text-fg-secondary">
              {t("admin.usersGroupsEmpty")}
            </p>
          ) : (
            groups.map((group) => (
              <label
                key={group.id}
                className="flex cursor-pointer items-center justify-between gap-3 rounded-sm border border-border px-2.5 py-2 text-sm text-fg hover:bg-surface-subtle"
              >
                <span className="min-w-0">
                  <span className="block truncate text-sm font-medium">
                    {group.name}
                  </span>
                  <span className="block truncate font-mono text-xs text-fg-secondary">
                    {group.permissions.length > 0
                      ? group.permissions.join(" · ")
                      : t("admin.groupsNoPermissions")}
                  </span>
                </span>
                <Switch
                  checked={selected.includes(group.id)}
                  onCheckedChange={(checked) => toggle(group.id, checked)}
                />
              </label>
            ))
          )}
        </DialogBody>
        <DialogFooter>
          <Button variant="secondary" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button
            variant="primary"
            disabled={save.isPending}
            onClick={() => save.mutate()}
          >
            {save.isPending && (
              <Loader2 size={16} strokeWidth={1.65} className="animate-spin" />
            )}
            {t("common.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export default function AdminUsersPage() {
  const [qInput, setQInput] = useState("");
  const [q, setQ] = useState("");

  useEffect(() => {
    const id = setTimeout(() => setQ(qInput.trim()), 300);
    return () => clearTimeout(id);
  }, [qInput]);

  const usersQuery = useInfiniteQuery({
    queryKey: ["admin-users", q],
    queryFn: ({ pageParam }) =>
      api.listUsers({ q: q || undefined, cursor: pageParam }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.meta?.next_cursor ?? undefined,
  });

  const users = (usersQuery.data?.pages ?? []).flatMap(
    (page) => page.data ?? [],
  );

  const patchUser = useMutation({
    mutationFn: ({
      id,
      body,
    }: {
      id: string;
      body: schemas["AdminUserUpdateRequest"];
    }) => api.updateUser(id, body),
    onSuccess: () => {
      invalidateUsers();
      toastSuccess(t("admin.usersSaved"));
    },
    onError: (err) => toastError(err),
  });

  const groupsQuery = useQuery({
    queryKey: ["admin-groups"],
    queryFn: () => api.listGroups(),
  });
  const groups = groupsQuery.data?.data ?? [];
  const groupNames = new Map(groups.map((g) => [g.id, g.name]));

  const [quotaTarget, setQuotaTarget] = useState<AdminUser | null>(null);
  const [groupTarget, setGroupTarget] = useState<AdminUser | null>(null);

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-xl font-semibold text-fg">{t("admin.usersTitle")}</h1>
        <div className="relative w-full sm:w-64">
          <Search
            size={16}
            strokeWidth={1.65}
            className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-fg-secondary"
          />
          <Input
            value={qInput}
            onChange={(e) => setQInput(e.target.value)}
            placeholder={t("admin.usersSearchPlaceholder")}
            className="pl-8"
          />
        </div>
      </div>

      {usersQuery.isPending ? (
        <TableSkeleton rows={6} cols={5} />
      ) : usersQuery.isError ? (
        <ErrorState
          error={usersQuery.error}
          onRetry={() => void usersQuery.refetch()}
        />
      ) : users.length === 0 ? (
        <EmptyState
          icon={Search}
          title={q ? t("gallery.emptySearchTitle") : t("common.none")}
          description={q ? t("gallery.emptySearchDesc") : undefined}
        />
      ) : (
        <div className="overflow-x-auto rounded-md border border-border bg-surface">
          <table className="w-full min-w-240 text-base">
            <thead>
              <tr className="border-b border-border text-left text-xs text-fg-secondary">
                <th className="px-3 py-2 font-medium">{t("admin.usersUsername")}</th>
                <th className="px-3 py-2 font-medium">{t("admin.usersEmail")}</th>
                <th className="px-3 py-2 font-medium">{t("admin.usersRole")}</th>
                <th className="px-3 py-2 font-medium">{t("admin.usersGroups")}</th>
                <th className="px-3 py-2 font-medium">{t("admin.usersStatus")}</th>
                <th className="px-3 py-2 font-medium">{t("admin.usersQuota")}</th>
                <th className="px-3 py-2 font-medium">{t("admin.usersLastLogin")}</th>
                <th className="px-3 py-2 font-medium">{t("common.actions")}</th>
              </tr>
            </thead>
            <tbody>
              {users.map((user) => (
                <tr
                  key={user.id}
                  className="border-b border-border/60 last:border-b-0"
                >
                  <td className="px-3 py-2.5">
                    <p className="text-sm font-medium text-fg">{user.username}</p>
                    <p className="font-mono text-xs text-fg-secondary">
                      {formatRelativeTime(user.created_at)}
                    </p>
                  </td>
                  <td className="break-all px-3 py-2.5 font-mono text-xs text-fg-secondary">
                    {user.email}
                  </td>
                  <td className="px-3 py-2.5">
                    <Select
                      value={user.role}
                      onValueChange={(role) =>
                        patchUser.mutate({
                          id: user.id,
                          body: { role: role as "admin" | "member" },
                        })
                      }
                    >
                      <SelectTrigger className="h-7 w-28">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="admin">{t("settings.roleAdmin")}</SelectItem>
                        <SelectItem value="member">{t("settings.roleMember")}</SelectItem>
                      </SelectContent>
                    </Select>
                  </td>
                  <td className="px-3 py-2.5">
                    <span
                      className="block max-w-40 truncate text-xs text-fg-secondary"
                      title={(user.group_ids ?? [])
                        .map((id) => groupNames.get(id))
                        .filter(Boolean)
                        .join("、")}
                    >
                      {(user.group_ids ?? []).length === 0
                        ? t("admin.usersGroupsNone")
                        : (user.group_ids ?? [])
                            .map((id) => groupNames.get(id))
                            .filter(Boolean)
                            .join("、")}
                    </span>
                  </td>
                  <td className="px-3 py-2.5">
                    <label className="flex items-center gap-2 text-sm text-fg-secondary">
                      <Switch
                        checked={user.status === "active"}
                        onCheckedChange={(checked) =>
                          patchUser.mutate({
                            id: user.id,
                            body: { status: checked ? "active" : "disabled" },
                          })
                        }
                      />
                      {user.status === "active"
                        ? t("common.enabled")
                        : t("common.disabled")}
                    </label>
                  </td>
                  <td className="px-3 py-2.5 font-mono text-xs text-fg-secondary">
                    {user.quota_bytes < 0
                      ? t("common.unlimited")
                      : formatBytes(user.quota_bytes)}
                  </td>
                  <td className="px-3 py-2.5 text-sm text-fg-secondary">
                    {user.last_login_at
                      ? formatRelativeTime(user.last_login_at)
                      : t("common.never")}
                  </td>
                  <td className="px-3 py-2.5">
                    <div className="flex flex-wrap gap-1.5">
                      <Button
                        variant="secondary"
                        size="sm"
                        onClick={() => setGroupTarget(user)}
                      >
                        {t("admin.usersGroupsEdit")}
                      </Button>
                      <Button
                        variant="secondary"
                        size="sm"
                        onClick={() => setQuotaTarget(user)}
                      >
                        {t("admin.usersQuotaEdit")}
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {users.length > 0 && usersQuery.hasNextPage && (
        <div className="flex justify-center">
          <Button
            variant="secondary"
            onClick={() => void usersQuery.fetchNextPage()}
            disabled={usersQuery.isFetchingNextPage}
          >
            {usersQuery.isFetchingNextPage
              ? t("common.loading")
              : t("gallery.loadMore")}
          </Button>
        </div>
      )}

      {quotaTarget && (
        <QuotaDialog user={quotaTarget} onClose={() => setQuotaTarget(null)} />
      )}

      {groupTarget && (
        <GroupAssignDialog
          user={groupTarget}
          groups={groups}
          onClose={() => setGroupTarget(null)}
        />
      )}
    </div>
  );
}
