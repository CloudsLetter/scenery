import { Loader2, Plus, UsersRound } from "lucide-react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm";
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
import { TableSkeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { toastError, toastSuccess } from "@/components/ui/toast";
import * as api from "@/lib/api/client";
import { t } from "@/lib/i18n/messages";
import { queryClient } from "@/lib/query-client";
import type { schemas } from "@/lib/api/client";

type Group = schemas["Group"];
type GroupPermission = NonNullable<schemas["GroupCreateRequest"]["permissions"]>[number];

const PERMISSIONS = [
  {
    value: "images:read",
    labelKey: "admin.permImagesRead",
    descKey: "admin.permImagesReadDesc",
  },
  {
    value: "images:write",
    labelKey: "admin.permImagesWrite",
    descKey: "admin.permImagesWriteDesc",
  },
  {
    value: "albums:read",
    labelKey: "admin.permAlbumsRead",
    descKey: "admin.permAlbumsReadDesc",
  },
  {
    value: "albums:write",
    labelKey: "admin.permAlbumsWrite",
    descKey: "admin.permAlbumsWriteDesc",
  },
] as const satisfies readonly {
  value: GroupPermission;
  labelKey:
    | "admin.permImagesRead"
    | "admin.permImagesWrite"
    | "admin.permAlbumsRead"
    | "admin.permAlbumsWrite";
  descKey:
    | "admin.permImagesReadDesc"
    | "admin.permImagesWriteDesc"
    | "admin.permAlbumsReadDesc"
    | "admin.permAlbumsWriteDesc";
}[];

function invalidateGroups() {
  void queryClient.invalidateQueries({ queryKey: ["admin-groups"] });
  void queryClient.invalidateQueries({ queryKey: ["admin-users"] });
  void queryClient.invalidateQueries({ queryKey: ["session"] });
}

function GroupDialog({
  open,
  onOpenChange,
  initial,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  initial: Group | null;
}) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [permissions, setPermissions] = useState<GroupPermission[]>([]);

  const [formKey, setFormKey] = useState<string | null>(null);
  const nextKey = `${open}:${initial?.id ?? "new"}`;
  if (formKey !== nextKey) {
    setFormKey(nextKey);
    if (open) {
      setName(initial?.name ?? "");
      setDescription(initial?.description ?? "");
      setPermissions((initial?.permissions ?? []) as GroupPermission[]);
    }
  }

  const save = useMutation({
    mutationFn: () => {
      const body = {
        name: name.trim(),
        description: description.trim(),
        permissions,
      };
      return initial
        ? api.updateGroup(initial.id, body)
        : api.createGroup(body);
    },
    onSuccess: () => {
      invalidateGroups();
      toastSuccess(t("admin.groupsSaved"));
      onOpenChange(false);
    },
    onError: (err) => toastError(err),
  });

  const togglePermission = (perm: GroupPermission, checked: boolean) => {
    setPermissions((prev) =>
      checked ? [...prev, perm] : prev.filter((p) => p !== perm),
    );
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>
            {initial ? t("admin.groupsEdit") : t("admin.groupsCreate")}
          </DialogTitle>
        </DialogHeader>
        <DialogBody className="flex flex-col gap-3">
          <div className="flex flex-col gap-1.5">
            <label htmlFor="group-name" className="text-sm font-medium text-fg">
              {t("admin.groupsName")}
            </label>
            <Input
              id="group-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={t("admin.groupsNamePlaceholder")}
              maxLength={64}
              autoFocus
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <label htmlFor="group-desc" className="text-sm font-medium text-fg">
              {t("admin.groupsDesc")}
            </label>
            <Textarea
              id="group-desc"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder={t("admin.groupsDescPlaceholder")}
              maxLength={255}
              rows={2}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <p className="text-sm font-medium text-fg">
              {t("admin.groupsPermissions")}
            </p>
            <div className="flex flex-col gap-1">
              {PERMISSIONS.map((perm) => (
                <label
                  key={perm.value}
                  className="flex cursor-pointer items-center justify-between gap-3 rounded-sm border border-border px-2.5 py-2 text-sm text-fg hover:bg-surface-subtle"
                >
                  <span className="min-w-0">
                    <span className="block font-mono text-xs text-fg-secondary">
                      {perm.value}
                    </span>
                    <span className="block font-medium">
                      {t(perm.labelKey)}
                    </span>
                    <span className="block text-xs text-fg-secondary">
                      {t(perm.descKey)}
                    </span>
                  </span>
                  <Switch
                    checked={permissions.includes(perm.value)}
                    onCheckedChange={(checked) =>
                      togglePermission(perm.value, checked)
                    }
                  />
                </label>
              ))}
            </div>
            <p className="text-xs text-fg-secondary">
              {t("admin.groupsPermissionsHint")}
            </p>
          </div>
        </DialogBody>
        <DialogFooter>
          <Button variant="secondary" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button
            variant="primary"
            disabled={save.isPending || !name.trim()}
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

export default function AdminGroupsPage() {
  const groupsQuery = useQuery({
    queryKey: ["admin-groups"],
    queryFn: () => api.listGroups(),
  });

  const [dialogOpen, setDialogOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<Group | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Group | null>(null);

  const groups = groupsQuery.data?.data ?? [];

  const deleteGroup = useMutation({
    mutationFn: (id: string) => api.deleteGroup(id),
    onSuccess: () => {
      invalidateGroups();
      toastSuccess(t("admin.groupsDeleted"));
      setDeleteTarget(null);
    },
    onError: (err) => {
      toastError(err);
      setDeleteTarget(null);
    },
  });

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-xl font-semibold text-fg">
          {t("admin.groupsTitle")}
        </h1>
        <Button
          variant="primary"
          onClick={() => {
            setEditTarget(null);
            setDialogOpen(true);
          }}
        >
          <Plus size={16} strokeWidth={1.65} />
          {t("admin.groupsCreate")}
        </Button>
      </div>

      {groupsQuery.isPending ? (
        <TableSkeleton rows={3} cols={3} />
      ) : groupsQuery.isError ? (
        <ErrorState
          error={groupsQuery.error}
          onRetry={() => void groupsQuery.refetch()}
        />
      ) : groups.length === 0 ? (
        <EmptyState
          icon={UsersRound}
          title={t("admin.groupsEmptyTitle")}
          description={t("admin.groupsEmptyDesc")}
        />
      ) : (
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
          {groups.map((group) => (
            <div
              key={group.id}
              className="flex flex-col gap-2.5 rounded-md border border-border bg-surface p-3.5"
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <p className="truncate text-sm font-medium text-fg">
                    {group.name}
                  </p>
                  <p className="mt-0.5 font-mono text-xs text-fg-secondary">
                    {t("admin.groupsMembers", { n: group.member_count })}
                  </p>
                </div>
              </div>
              <p className="line-clamp-2 min-h-8 text-xs text-fg-secondary">
                {group.description || "—"}
              </p>
              <div className="flex flex-wrap gap-1.5">
                {group.permissions.length === 0 ? (
                  <span className="rounded-[3px] border border-border px-1.5 py-0.5 text-xs text-fg-secondary">
                    {t("admin.groupsNoPermissions")}
                  </span>
                ) : (
                  group.permissions.map((perm) => (
                    <span
                      key={perm}
                      className="rounded-[3px] border border-border px-1.5 py-0.5 font-mono text-xs text-fg-secondary"
                    >
                      {perm}
                    </span>
                  ))
                )}
              </div>
              <div className="mt-1 flex flex-wrap gap-1.5">
                <Button
                  variant="secondary"
                  size="sm"
                  onClick={() => {
                    setEditTarget(group);
                    setDialogOpen(true);
                  }}
                >
                  {t("common.edit")}
                </Button>
                <Button
                  variant="dangerSecondary"
                  size="sm"
                  onClick={() => setDeleteTarget(group)}
                >
                  {t("common.delete")}
                </Button>
              </div>
            </div>
          ))}
        </div>
      )}

      <GroupDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        initial={editTarget}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null);
        }}
        title={t("admin.groupsDeleteTitle")}
        description={t("admin.groupsDeleteDesc")}
        confirmText={t("common.delete")}
        danger
        loading={deleteGroup.isPending}
        onConfirm={() => {
          if (deleteTarget) deleteGroup.mutate(deleteTarget.id);
        }}
      />
    </div>
  );
}
