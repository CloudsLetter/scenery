import { Copy, Loader2, ShieldCheck } from "lucide-react";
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
import type { schemas } from "@/lib/api/client";

type SSOConfig = schemas["SSOConfig"];
type SSOConfigUpdate = schemas["SSOConfigUpdateRequest"];

function parseDomains(raw: string): string[] {
  return raw
    .split(/[\s,]+/)
    .map((d) => d.trim())
    .filter(Boolean);
}

export default function AdminSsoPage() {
  const configQuery = useQuery({
    queryKey: ["admin-sso-config"],
    queryFn: () => api.getSsoConfig(),
  });

  const [enabled, setEnabled] = useState(false);
  const [issuer, setIssuer] = useState("");
  const [clientId, setClientId] = useState("");
  const [clientSecret, setClientSecret] = useState("");
  const [clearSecret, setClearSecret] = useState(false);
  const [scopes, setScopes] = useState("openid email profile");
  const [displayName, setDisplayName] = useState("SSO");
  const [allowedDomains, setAllowedDomains] = useState("");
  const [autoCreate, setAutoCreate] = useState(true);
  const [syncGroups, setSyncGroups] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);

  const fillForm = (config: SSOConfig) => {
    setEnabled(config.enabled);
    setIssuer(config.issuer);
    setClientId(config.client_id);
    setClientSecret("");
    setClearSecret(false);
    setScopes(config.scopes || "openid email profile");
    setDisplayName(config.display_name || "SSO");
    setAllowedDomains((config.allowed_domains ?? []).join(", "));
    setAutoCreate(config.auto_create);
    setSyncGroups(config.sync_groups);
    setFormError(null);
  };

  // 首次加载及每次重新获取后对齐一次表单（渲染期状态调整）。
  const [syncedAt, setSyncedAt] = useState(0);
  if (configQuery.data && configQuery.dataUpdatedAt !== syncedAt) {
    setSyncedAt(configQuery.dataUpdatedAt);
    fillForm(configQuery.data);
  }

  const save = useMutation({
    mutationFn: () => {
      const body: SSOConfigUpdate = {
        enabled,
        issuer: issuer.trim(),
        client_id: clientId.trim(),
        scopes: scopes.trim(),
        display_name: displayName.trim(),
        allowed_domains: parseDomains(allowedDomains),
        auto_create: autoCreate,
        sync_groups: syncGroups,
      };
      if (clearSecret) {
        body.clear_client_secret = true;
      } else if (clientSecret.trim()) {
        body.client_secret = clientSecret.trim();
      }
      return api.updateSsoConfig(body);
    },
    onSuccess: () => {
      setClientSecret("");
      setClearSecret(false);
      setFormError(null);
      void configQuery.refetch();
      toastSuccess(t("admin.ssoSaved"));
    },
    onError: (err) => {
      const message =
        err instanceof Error ? err.message : t("error.unknown");
      setFormError(message);
      toastError(err);
    },
  });

  const copyCallback = async () => {
    const url = configQuery.data?.callback_url;
    if (!url) return;
    try {
      await navigator.clipboard.writeText(url);
      toastSuccess(t("common.copied"));
    } catch {
      toastError(new Error(t("common.copyFailed")));
    }
  };

  if (configQuery.isPending) {
    return (
      <div className="flex flex-col gap-4 p-4 md:p-6">
        <Skeleton className="h-7 w-40" />
        <Skeleton className="h-20 w-full max-w-2xl rounded-md" />
        <Skeleton className="h-72 w-full max-w-2xl rounded-md" />
      </div>
    );
  }

  if (configQuery.isError) {
    return (
      <div className="p-4 md:p-6">
        <ErrorState
          error={configQuery.error}
          onRetry={() => void configQuery.refetch()}
        />
      </div>
    );
  }

  const config = configQuery.data;
  const hasSecret = config.has_client_secret;
  const isDbSource = config.source === "db";

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      <div className="flex flex-col gap-1">
        <h1 className="flex items-center gap-2 text-xl font-semibold text-fg">
          <ShieldCheck size={20} strokeWidth={1.65} />
          {t("admin.ssoTitle")}
        </h1>
        <p className="text-sm text-fg-secondary">{t("admin.ssoSubtitle")}</p>
      </div>

      <div className="flex max-w-2xl flex-col gap-4">
        {/* 来源与回调地址。 */}
        <div className="flex flex-col gap-3 rounded-md border border-border bg-surface p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-sm font-medium text-fg">
              {t("admin.ssoSource")}
            </span>
            <span className="rounded-[3px] border border-border bg-surface-subtle px-2 py-0.5 font-mono text-xs text-fg">
              {isDbSource
                ? t("admin.ssoSourceDb")
                : t("admin.ssoSourceEnv")}
            </span>
          </div>
          <p className="text-xs text-fg-secondary">
            {isDbSource
              ? t("admin.ssoSourceDbHint")
              : t("admin.ssoSourceEnvHint")}
          </p>

          <div className="flex flex-col gap-1.5">
            <label className="text-sm font-medium text-fg">
              {t("admin.ssoCallbackUrl")}
            </label>
            <div className="flex min-w-0 items-center gap-1.5">
              <code className="min-w-0 flex-1 overflow-x-auto rounded-sm border border-border bg-surface-subtle px-2.5 py-1.5 font-mono text-xs text-fg">
                {config.callback_url}
              </code>
              <Button
                variant="secondary"
                size="sm"
                onClick={() => void copyCallback()}
              >
                <Copy size={14} strokeWidth={1.65} />
                {t("common.copy")}
              </Button>
            </div>
            <p className="text-xs text-fg-secondary">
              {t("admin.ssoCallbackHint")}
            </p>
          </div>
        </div>

        {/* 配置表单。 */}
        <div className="flex flex-col gap-5 rounded-md border border-border bg-surface p-4">
          <div className="flex items-start justify-between gap-3">
            <div>
              <p className="text-sm font-medium text-fg">
                {t("admin.ssoEnabled")}
              </p>
              <p className="text-xs text-fg-secondary">
                {t("admin.ssoEnabledHint")}
              </p>
            </div>
            <Switch
              checked={enabled}
              onCheckedChange={setEnabled}
              aria-label={t("admin.ssoEnabled")}
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <label htmlFor="sso-issuer" className="text-sm font-medium text-fg">
              {t("admin.ssoIssuer")}
            </label>
            <Input
              id="sso-issuer"
              value={issuer}
              onChange={(e) => setIssuer(e.target.value)}
              placeholder={t("admin.ssoIssuerPlaceholder")}
              autoComplete="off"
              spellCheck={false}
            />
            <p className="text-xs text-fg-secondary">
              {t("admin.ssoIssuerHint")}
            </p>
          </div>

          <div className="flex flex-col gap-1.5">
            <label
              htmlFor="sso-client-id"
              className="text-sm font-medium text-fg"
            >
              {t("admin.ssoClientId")}
            </label>
            <Input
              id="sso-client-id"
              value={clientId}
              onChange={(e) => setClientId(e.target.value)}
              autoComplete="off"
              spellCheck={false}
              maxLength={255}
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <div className="flex items-center gap-2">
              <label
                htmlFor="sso-client-secret"
                className="text-sm font-medium text-fg"
              >
                {t("admin.ssoClientSecret")}
              </label>
              {hasSecret && (
                <span className="rounded-[3px] border border-border bg-surface-subtle px-1.5 py-0.5 text-xs text-fg-secondary">
                  {t("admin.ssoSecretConfigured")}
                </span>
              )}
            </div>
            <Input
              id="sso-client-secret"
              type="password"
              value={clientSecret}
              onChange={(e) => setClientSecret(e.target.value)}
              placeholder={
                hasSecret
                  ? t("admin.ssoSecretPlaceholderConfigured")
                  : t("admin.ssoSecretPlaceholder")
              }
              autoComplete="new-password"
              disabled={clearSecret}
            />
            <p className="text-xs text-fg-secondary">
              {t("admin.ssoSecretHint")}
            </p>
            {hasSecret && (
              <label className="flex cursor-pointer items-center justify-between gap-3 rounded-sm border border-border px-2.5 py-2 text-sm text-fg hover:bg-surface-subtle">
                <span className="min-w-0">
                  <span className="block font-medium">
                    {t("admin.ssoClearSecret")}
                  </span>
                  <span className="block text-xs text-fg-secondary">
                    {t("admin.ssoClearSecretHint")}
                  </span>
                </span>
                <Switch
                  checked={clearSecret}
                  onCheckedChange={(checked) => {
                    setClearSecret(checked);
                    if (checked) setClientSecret("");
                  }}
                  aria-label={t("admin.ssoClearSecret")}
                />
              </label>
            )}
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <label
                htmlFor="sso-display-name"
                className="text-sm font-medium text-fg"
              >
                {t("admin.ssoDisplayName")}
              </label>
              <Input
                id="sso-display-name"
                value={displayName}
                onChange={(e) => setDisplayName(e.target.value)}
                maxLength={64}
              />
              <p className="text-xs text-fg-secondary">
                {t("admin.ssoDisplayNameHint")}
              </p>
            </div>

            <div className="flex flex-col gap-1.5">
              <label htmlFor="sso-scopes" className="text-sm font-medium text-fg">
                {t("admin.ssoScopes")}
              </label>
              <Input
                id="sso-scopes"
                value={scopes}
                onChange={(e) => setScopes(e.target.value)}
                autoComplete="off"
                spellCheck={false}
              />
              <p className="text-xs text-fg-secondary">
                {t("admin.ssoScopesHint")}
              </p>
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <label
              htmlFor="sso-allowed-domains"
              className="text-sm font-medium text-fg"
            >
              {t("admin.ssoAllowedDomains")}
            </label>
            <Input
              id="sso-allowed-domains"
              value={allowedDomains}
              onChange={(e) => setAllowedDomains(e.target.value)}
              placeholder={t("admin.ssoAllowedDomainsPlaceholder")}
              autoComplete="off"
              spellCheck={false}
            />
            <p className="text-xs text-fg-secondary">
              {t("admin.ssoAllowedDomainsHint")}
            </p>
          </div>

          <div className="flex items-start justify-between gap-3">
            <div>
              <p className="text-sm font-medium text-fg">
                {t("admin.ssoAutoCreate")}
              </p>
              <p className="text-xs text-fg-secondary">
                {t("admin.ssoAutoCreateHint")}
              </p>
            </div>
            <Switch
              checked={autoCreate}
              onCheckedChange={setAutoCreate}
              aria-label={t("admin.ssoAutoCreate")}
            />
          </div>

          <div className="flex items-start justify-between gap-3">
            <div>
              <p className="text-sm font-medium text-fg">
                {t("admin.ssoSyncGroups")}
              </p>
              <p className="text-xs text-fg-secondary">
                {t("admin.ssoSyncGroupsHint")}
              </p>
            </div>
            <Switch
              checked={syncGroups}
              onCheckedChange={setSyncGroups}
              aria-label={t("admin.ssoSyncGroups")}
            />
          </div>

          {formError && (
            <p className="text-sm text-danger" role="alert">
              {formError}
            </p>
          )}

          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant="primary"
              disabled={save.isPending}
              onClick={() => save.mutate()}
            >
              {save.isPending && (
                <Loader2
                  size={16}
                  strokeWidth={1.65}
                  className="animate-spin"
                />
              )}
              {save.isPending ? t("common.saving") : t("common.save")}
            </Button>
            <Button
              variant="secondary"
              disabled={save.isPending}
              onClick={() => fillForm(config)}
            >
              {t("admin.ssoReset")}
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}
