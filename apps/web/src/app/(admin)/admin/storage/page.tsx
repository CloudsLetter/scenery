
import { HardDrive, Loader2, Plus, Zap } from "lucide-react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { ByteSizeField } from "@/components/ui/byte-size-field";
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
import { Switch } from "@/components/ui/switch";
import { TableSkeleton } from "@/components/ui/skeleton";
import { toastError, toastSuccess } from "@/components/ui/toast";
import * as api from "@/lib/api/client";
import {
  byteSizeToBytes,
  bytesToByteSize,
  type ByteSizeValue,
} from "@/lib/byte-size";
import { t } from "@/lib/i18n/messages";
import { queryClient } from "@/lib/query-client";
import type { schemas } from "@/lib/api/client";
import { cn } from "@/lib/utils";

type Policy = schemas["StoragePolicy"];

/** 与后端 / OpenAPI 保持一致：单文件上限最大 100 MiB。 */
const MAX_POLICY_FILE_BYTES = 100 * 1024 * 1024;

function invalidatePolicies() {
  void queryClient.invalidateQueries({ queryKey: ["admin-policies"] });
}

interface PolicyFormState {
  name: string;
  driver_type: "local" | "s3";
  is_default: boolean;
  custom_domain: string;
  max_file_bytes: ByteSizeValue;
  allowed_mimes: string;
  local_root: string;
  s3_endpoint: string;
  s3_region: string;
  s3_bucket: string;
  s3_base_path: string;
  s3_use_path_style: boolean;
  s3_access_key_id: string;
  s3_secret: string;
}

const emptyForm: PolicyFormState = {
  name: "",
  driver_type: "local",
  is_default: false,
  custom_domain: "",
  max_file_bytes: { amount: "", unit: "MB" },
  allowed_mimes: "image/jpeg, image/png, image/webp, image/gif",
  local_root: "uploads",
  s3_endpoint: "",
  s3_region: "auto",
  s3_bucket: "",
  s3_base_path: "",
  s3_use_path_style: false,
  s3_access_key_id: "",
  s3_secret: "",
};

function buildUpsert(
  form: PolicyFormState,
  maxFileBytes?: number,
): schemas["PolicyUpsertRequest"] {
  const base: schemas["PolicyUpsertRequest"] = {
    name: form.name.trim(),
    driver_type: form.driver_type,
    is_default: form.is_default,
    custom_domain: form.custom_domain.trim() || null,
    max_file_bytes: maxFileBytes,
    allowed_mimes: form.allowed_mimes
      .split(/[\s,]+/)
      .map((s) => s.trim())
      .filter(Boolean),
  };
  if (form.driver_type === "local") {
    base.local = { root: form.local_root.trim() || undefined };
  } else {
    base.s3 = {
      endpoint: form.s3_endpoint.trim(),
      region: form.s3_region.trim() || "auto",
      bucket: form.s3_bucket.trim(),
      base_path: form.s3_base_path.trim() || undefined,
      use_path_style: form.s3_use_path_style,
      access_key_id: form.s3_access_key_id.trim() || undefined,
      // 留空表示保留原值（后端不回显 Secret）。
      secret_access_key: form.s3_secret.trim() || undefined,
    };
  }
  return base;
}

function PolicyDialog({
  open,
  onOpenChange,
  initial,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** 编辑时传入既有策略。 */
  initial: Policy | null;
}) {
  const [form, setForm] = useState<PolicyFormState>(emptyForm);

  // 打开时初始化表单（渲染期状态调整，随 open / initial 变化对齐一次）。
  const [formKey, setFormKey] = useState<string | null>(null);
  const nextKey = `${open}:${initial?.id ?? "new"}`;
  if (formKey !== nextKey) {
    setFormKey(nextKey);
    if (open) {
      if (initial) {
        setForm({
          name: initial.name,
          driver_type: initial.driver_type,
          is_default: initial.is_default,
          custom_domain: initial.custom_domain ?? "",
          max_file_bytes:
            initial.max_file_bytes > 0
              ? bytesToByteSize(initial.max_file_bytes)
              : { amount: "", unit: "MB" },
          allowed_mimes: (initial.allowed_mimes ?? []).join(", "),
          local_root: initial.local?.root ?? "uploads",
          s3_endpoint: initial.s3?.endpoint ?? "",
          s3_region: initial.s3?.region ?? "auto",
          s3_bucket: initial.s3?.bucket ?? "",
          s3_base_path: initial.s3?.base_path ?? "",
          s3_use_path_style: initial.s3?.use_path_style ?? false,
          s3_access_key_id: initial.s3?.access_key_id ?? "",
          s3_secret: "",
        });
      } else {
        setForm(emptyForm);
      }
    }
  }

  const maxFileEmpty = form.max_file_bytes.amount.trim() === "";
  const maxFileBytes = maxFileEmpty
    ? undefined
    : (byteSizeToBytes(form.max_file_bytes) ?? undefined);
  const maxFileError = maxFileEmpty
    ? undefined
    : maxFileBytes == null || maxFileBytes > MAX_POLICY_FILE_BYTES
      ? t("admin.storageMaxFileInvalid")
      : undefined;

  const save = useMutation({
    mutationFn: () => {
      const body = buildUpsert(form, maxFileBytes);
      return initial
        ? api.updatePolicy(initial.id, body)
        : api.createPolicy(body);
    },
    onSuccess: () => {
      invalidatePolicies();
      toastSuccess(t("admin.storageSaved"));
      onOpenChange(false);
    },
    onError: (err) => toastError(err),
  });

  const set = <K extends keyof PolicyFormState>(
    key: K,
    value: PolicyFormState[K],
  ) => setForm((f) => ({ ...f, [key]: value }));

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>
            {initial ? t("common.edit") : t("admin.storageCreate")}
          </DialogTitle>
        </DialogHeader>
        <DialogBody className="flex flex-col gap-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium text-fg">
                {t("admin.storageName")}
              </label>
              <Input
                value={form.name}
                onChange={(e) => set("name", e.target.value)}
                maxLength={64}
                autoFocus
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium text-fg">
                {t("admin.storageDriver")}
              </label>
              <div className="flex gap-2">
                {(["local", "s3"] as const).map((driver) => (
                  <button
                    key={driver}
                    onClick={() => set("driver_type", driver)}
                    className={cn(
                      "h-8 flex-1 rounded-sm border text-sm transition-colors duration-150",
                      form.driver_type === driver
                        ? "border-accent bg-accent-subtle font-medium text-fg"
                        : "border-border bg-surface text-fg-secondary hover:bg-surface-subtle",
                    )}
                  >
                    {driver === "local"
                      ? t("admin.storageDriverLocal")
                      : t("admin.storageDriverS3")}
                  </button>
                ))}
              </div>
            </div>
          </div>

          {form.driver_type === "local" ? (
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium text-fg">
                {t("admin.storageLocalRoot")}
              </label>
              <Input
                value={form.local_root}
                onChange={(e) => set("local_root", e.target.value)}
                placeholder="uploads"
              />
            </div>
          ) : (
            <div className="flex flex-col gap-3">
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="flex flex-col gap-1.5">
                  <label className="text-sm font-medium text-fg">
                    {t("admin.storageS3Endpoint")}
                  </label>
                  <Input
                    value={form.s3_endpoint}
                    onChange={(e) => set("s3_endpoint", e.target.value)}
                    placeholder="https://s3.example.com"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <label className="text-sm font-medium text-fg">
                    {t("admin.storageS3Region")}
                  </label>
                  <Input
                    value={form.s3_region}
                    onChange={(e) => set("s3_region", e.target.value)}
                    placeholder="auto"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <label className="text-sm font-medium text-fg">
                    {t("admin.storageS3Bucket")}
                  </label>
                  <Input
                    value={form.s3_bucket}
                    onChange={(e) => set("s3_bucket", e.target.value)}
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <label className="text-sm font-medium text-fg">
                    {t("admin.storageS3BasePath")}
                  </label>
                  <Input
                    value={form.s3_base_path}
                    onChange={(e) => set("s3_base_path", e.target.value)}
                    placeholder="scenery"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <label className="text-sm font-medium text-fg">
                    {t("admin.storageS3AccessKey")}
                  </label>
                  <Input
                    value={form.s3_access_key_id}
                    onChange={(e) => set("s3_access_key_id", e.target.value)}
                    autoComplete="off"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <label className="text-sm font-medium text-fg">
                    {t("admin.storageS3Secret")}
                  </label>
                  <Input
                    type="password"
                    value={form.s3_secret}
                    onChange={(e) => set("s3_secret", e.target.value)}
                    placeholder={
                      initial
                        ? t("admin.storageS3SecretHint")
                        : undefined
                    }
                    autoComplete="new-password"
                  />
                  {initial && (
                    <p className="text-xs text-fg-secondary">
                      {t("admin.storageS3SecretHint")}
                    </p>
                  )}
                </div>
              </div>
              <label className="flex items-center justify-between gap-2 rounded-sm border border-border px-2.5 py-2 text-sm text-fg">
                {t("admin.storageS3PathStyle")}
                <Switch
                  checked={form.s3_use_path_style}
                  onCheckedChange={(v) => set("s3_use_path_style", v)}
                />
              </label>
            </div>
          )}

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium text-fg">
                {t("admin.storageCustomDomain")}
              </label>
              <Input
                value={form.custom_domain}
                onChange={(e) => set("custom_domain", e.target.value)}
                placeholder="img.example.com"
              />
              <p className="text-xs text-fg-secondary">
                {t("admin.storageCustomDomainHint")}
              </p>
            </div>
            <div className="flex flex-col gap-1.5">
              <label htmlFor="policy-max-file" className="text-sm font-medium text-fg">
                {t("admin.storageMaxFile")}
              </label>
              <ByteSizeField
                id="policy-max-file"
                value={form.max_file_bytes}
                onChange={(value) => set("max_file_bytes", value)}
                unitLabel={t("admin.byteSizeUnit")}
                placeholder="50"
                invalid={Boolean(maxFileError)}
                error={maxFileError}
                hint={t("admin.storageMaxFileHint")}
              />
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <label className="text-sm font-medium text-fg">
              {t("admin.storageAllowedMimes")}
            </label>
            <Input
              value={form.allowed_mimes}
              onChange={(e) => set("allowed_mimes", e.target.value)}
              placeholder="image/jpeg, image/png, image/webp, image/gif"
            />
          </div>

          <label className="flex items-center justify-between gap-2 rounded-sm border border-border px-2.5 py-2 text-sm text-fg">
            {t("common.setAsDefault")}
            <Switch
              checked={form.is_default}
              onCheckedChange={(v) => set("is_default", v)}
            />
          </label>
        </DialogBody>
        <DialogFooter>
          <Button variant="secondary" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button
            variant="primary"
            disabled={save.isPending || !form.name.trim() || Boolean(maxFileError)}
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

export default function AdminStoragePage() {
  const policiesQuery = useQuery({
    queryKey: ["admin-policies"],
    queryFn: () => api.listPolicies(),
  });

  const [dialogOpen, setDialogOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<Policy | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Policy | null>(null);
  const [testingId, setTestingId] = useState<string | null>(null);

  const policies = policiesQuery.data ?? [];

  const deletePolicy = useMutation({
    mutationFn: (id: string) => api.deletePolicy(id),
    onSuccess: () => {
      invalidatePolicies();
      toastSuccess(t("common.saved"));
      setDeleteTarget(null);
    },
    onError: (err) => {
      toastError(err);
      setDeleteTarget(null);
    },
  });

  const runTest = async (id: string) => {
    setTestingId(id);
    try {
      const result = await api.testPolicy(id);
      if (result.ok) {
        toastSuccess(t("admin.storageTestOk", { ms: result.latency_ms ?? 0 }));
      } else {
        toastError(
          new Error(
            t("admin.storageTestFail", { error: result.error ?? "—" }),
          ),
        );
      }
    } catch (err) {
      toastError(err);
    } finally {
      setTestingId(null);
    }
  };

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-xl font-semibold text-fg">
          {t("admin.storageTitle")}
        </h1>
        <Button
          variant="primary"
          onClick={() => {
            setEditTarget(null);
            setDialogOpen(true);
          }}
        >
          <Plus size={16} strokeWidth={1.65} />
          {t("admin.storageCreate")}
        </Button>
      </div>

      {policiesQuery.isPending ? (
        <TableSkeleton rows={3} cols={3} />
      ) : policiesQuery.isError ? (
        <ErrorState
          error={policiesQuery.error}
          onRetry={() => void policiesQuery.refetch()}
        />
      ) : policies.length === 0 ? (
        <EmptyState
          icon={HardDrive}
          title={t("admin.storageEmpty")}
          description={t("admin.storageCreate")}
        />
      ) : (
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
          {policies.map((policy) => (
            <div
              key={policy.id}
              className="flex flex-col gap-2.5 rounded-md border border-border bg-surface p-3.5"
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <HardDrive
                    size={16}
                    strokeWidth={1.65}
                    className="shrink-0 text-fg-secondary"
                  />
                  <p className="truncate text-sm font-medium text-fg">
                    {policy.name}
                  </p>
                </div>
                {policy.is_default && (
                  <span className="shrink-0 rounded-[3px] border border-accent/40 bg-accent-subtle px-1.5 py-0.5 text-xs text-accent">
                    {t("common.default")}
                  </span>
                )}
              </div>

              <p className="font-mono text-xs text-fg-secondary">
                {policy.driver_type === "local"
                  ? `${t("admin.storageDriverLocal")} · ${policy.local?.root || "blobs"}`
                  : `${t("admin.storageDriverS3")} · ${policy.s3?.bucket ?? "—"}${policy.s3?.has_secret ? " · Secret " + t("common.enabled") : ""}`}
              </p>
              <p className="font-mono text-xs text-fg-secondary">
                {policy.custom_domain ?? t("admin.storageCustomDomainHint")}
              </p>

              <div className="mt-1 flex flex-wrap gap-1.5">
                <Button
                  variant="secondary"
                  size="sm"
                  onClick={() => {
                    setEditTarget(policy);
                    setDialogOpen(true);
                  }}
                >
                  {t("common.edit")}
                </Button>
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={testingId === policy.id}
                  onClick={() => void runTest(policy.id)}
                >
                  {testingId === policy.id ? (
                    <Loader2
                      size={16}
                      strokeWidth={1.65}
                      className="animate-spin"
                    />
                  ) : (
                    <Zap size={16} strokeWidth={1.65} />
                  )}
                  {testingId === policy.id
                    ? t("common.testing")
                    : t("common.test")}
                </Button>
                {!policy.is_default && (
                  <Button
                    variant="dangerSecondary"
                    size="sm"
                    onClick={() => setDeleteTarget(policy)}
                  >
                    {t("common.delete")}
                  </Button>
                )}
              </div>
            </div>
          ))}
        </div>
      )}

      <PolicyDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        initial={editTarget}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null);
        }}
        title={t("admin.storageDeleteConfirmTitle")}
        description={t("admin.storageDeleteConfirmDesc")}
        confirmText={t("common.delete")}
        danger
        loading={deletePolicy.isPending}
        onConfirm={() => {
          if (deleteTarget) deletePolicy.mutate(deleteTarget.id);
        }}
      />
    </div>
  );
}
