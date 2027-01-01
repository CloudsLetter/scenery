"use client";

import { Loader2 } from "lucide-react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { ErrorState } from "@/components/ui/error-state";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { toastError, toastSuccess } from "@/components/ui/toast";
import * as api from "@/lib/api/client";
import { t } from "@/lib/i18n/messages";

/**
 * 系统设置：注册开关 / 站点名称 / 回收站天数 / WebP 质量 / AVIF / 原图保留。
 */
export default function AdminSettingsPage() {
  const settingsQuery = useQuery({
    queryKey: ["admin-settings"],
    queryFn: () => api.getSettings(),
  });

  const [siteName, setSiteName] = useState("");
  const [registrationEnabled, setRegistrationEnabled] = useState(false);
  const [trashDays, setTrashDays] = useState("14");
  const [webpQuality, setWebpQuality] = useState("82");
  const [avifEnabled, setAvifEnabled] = useState(false);
  const [keepOriginal, setKeepOriginal] = useState(true);
  const avifAvailable = settingsQuery.data?.avif_available ?? false;

  // 数据到达时对齐一次（渲染期状态调整）。
  const [synced, setSynced] = useState(false);
  if (settingsQuery.data && !synced) {
    setSynced(true);
    setSiteName(settingsQuery.data.site_name);
    setRegistrationEnabled(settingsQuery.data.registration_enabled);
    setTrashDays(String(settingsQuery.data.trash_retention_days));
    setWebpQuality(String(settingsQuery.data.webp_quality));
    setAvifEnabled(avifAvailable && settingsQuery.data.avif_enabled);
    setKeepOriginal(settingsQuery.data.keep_original);
  }

  const save = useMutation({
    mutationFn: () =>
      api.updateSettings({
        site_name: siteName.trim() || undefined,
        registration_enabled: registrationEnabled,
        trash_retention_days: Number(trashDays) || undefined,
        webp_quality: Number(webpQuality) || undefined,
        avif_enabled: avifEnabled,
        keep_original: keepOriginal,
      }),
    onSuccess: () => {
      void settingsQuery.refetch();
      toastSuccess(t("admin.settingsSaved"));
    },
    onError: (err) => toastError(err),
  });

  if (settingsQuery.isPending) {
    return (
      <div className="flex flex-col gap-4 p-4 md:p-6">
        <Skeleton className="h-7 w-32" />
        <Skeleton className="h-40 w-full max-w-xl rounded-md" />
        <Skeleton className="h-64 w-full max-w-xl rounded-md" />
      </div>
    );
  }

  if (settingsQuery.isError) {
    return (
      <div className="p-4 md:p-6">
        <ErrorState
          error={settingsQuery.error}
          onRetry={() => void settingsQuery.refetch()}
        />
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      <h1 className="text-xl font-semibold text-fg">
        {t("admin.settingsTitle")}
      </h1>

      <div className="flex max-w-xl flex-col gap-5 rounded-md border border-border bg-surface p-4">
        {/* 站点名称。 */}
        <div className="flex flex-col gap-1.5">
          <label htmlFor="site-name" className="text-sm font-medium text-fg">
            {t("admin.settingsSiteName")}
          </label>
          <Input
            id="site-name"
            value={siteName}
            onChange={(e) => setSiteName(e.target.value)}
            maxLength={64}
          />
        </div>

        {/* 注册开关。 */}
        <div className="flex items-center justify-between gap-3">
          <div>
            <p className="text-sm font-medium text-fg">
              {t("admin.settingsRegistration")}
            </p>
            <p className="text-xs text-fg-secondary">
              {t("admin.settingsRegistrationHint")}
            </p>
          </div>
          <Switch
            checked={registrationEnabled}
            onCheckedChange={setRegistrationEnabled}
          />
        </div>

        {/* 回收站保留天数。 */}
        <div className="flex flex-col gap-1.5">
          <label htmlFor="trash-days" className="text-sm font-medium text-fg">
            {t("admin.settingsTrashDays")}
          </label>
          <Input
            id="trash-days"
            type="number"
            min={1}
            value={trashDays}
            onChange={(e) => setTrashDays(e.target.value)}
            className="w-32"
          />
        </div>

        {/* WebP 质量。 */}
        <div className="flex flex-col gap-1.5">
          <label htmlFor="webp-quality" className="text-sm font-medium text-fg">
            {t("admin.settingsWebpQuality")}
          </label>
          <Input
            id="webp-quality"
            type="number"
            min={30}
            max={100}
            value={webpQuality}
            onChange={(e) => setWebpQuality(e.target.value)}
            className="w-32"
          />
        </div>

        {/* AVIF。 */}
        <div className="flex flex-col gap-1.5">
          <div className="flex items-center justify-between gap-3">
            <p className="text-sm font-medium text-fg">
              {t("admin.settingsAvif")}
            </p>
            <Switch
              checked={avifAvailable && avifEnabled}
              disabled={!avifAvailable}
              onCheckedChange={setAvifEnabled}
            />
          </div>
          {!avifAvailable && (
            <p className="text-xs text-fg-secondary">
              {t("admin.settingsAvifUnavailable")}
            </p>
          )}
        </div>

        {/* 原图保留。 */}
        <div className="flex items-center justify-between gap-3">
          <p className="text-sm font-medium text-fg">
            {t("admin.settingsKeepOriginal")}
          </p>
          <Switch checked={keepOriginal} onCheckedChange={setKeepOriginal} />
        </div>

        <div className="mt-1">
          <Button
            variant="primary"
            disabled={save.isPending}
            onClick={() => save.mutate()}
          >
            {save.isPending && (
              <Loader2 size={16} strokeWidth={1.65} className="animate-spin" />
            )}
            {save.isPending ? t("common.saving") : t("common.save")}
          </Button>
        </div>
      </div>
    </div>
  );
}
