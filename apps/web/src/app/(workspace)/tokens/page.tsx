
import { KeyRound, Loader2 } from "lucide-react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import { Suspense, useState } from "react";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm";
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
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
import { formatDateTime, formatRelativeTime } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import { queryClient } from "@/lib/query-client";
import { useSession } from "@/lib/api/use-session";
import { cn } from "@/lib/utils";

const SCOPES = [
  { value: "images:read", label: "tokens.scopeImagesRead" },
  { value: "images:write", label: "tokens.scopeImagesWrite" },
  { value: "albums:read", label: "tokens.scopeAlbumsRead" },
  { value: "albums:write", label: "tokens.scopeAlbumsWrite" },
  { value: "admin", label: "tokens.scopeAdmin" },
] as const;

type Scope = (typeof SCOPES)[number]["value"];

function invalidateTokens() {
  void queryClient.invalidateQueries({ queryKey: ["tokens"] });
}

function CreateTokenDialog({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { isAdmin } = useSession();
  const availableScopes = SCOPES.filter(
    (s) => s.value !== "admin" || isAdmin,
  );
  const [name, setName] = useState("");
  const [scopes, setScopes] = useState<Scope[]>(["images:write"]);
  const [neverExpires, setNeverExpires] = useState(true);
  const [days, setDays] = useState("30");

  // 一次性明文结果。
  const [plainToken, setPlainToken] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  const create = useMutation({
    mutationFn: () =>
      api.createToken({
        name: name.trim(),
        scopes,
        expires_at: neverExpires
          ? null
          : new Date(Date.now() + Number(days) * 86_400_000).toISOString(),
      }),
    onSuccess: (data) => {
      invalidateTokens();
      setPlainToken(data.plain_token ?? "");
    },
    onError: (err) => toastError(err),
  });

  // 关闭时复位（渲染期状态调整，随 open 变化对齐一次）。
  const [lastOpen, setLastOpen] = useState(open);
  if (lastOpen !== open) {
    setLastOpen(open);
    if (!open) {
      setPlainToken(null);
      setCopied(false);
      setName("");
      setScopes(["images:write"]);
      setNeverExpires(true);
    }
  }

  const toggleScope = (scope: Scope, checked: boolean) => {
    setScopes((prev) =>
      checked ? [...prev, scope] : prev.filter((s) => s !== scope),
    );
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-sm">
        {plainToken === null ? (
          <>
            <DialogHeader>
              <DialogTitle>{t("tokens.createTitle")}</DialogTitle>
            </DialogHeader>
            <DialogBody className="flex flex-col gap-3">
              <div className="flex flex-col gap-1.5">
                <label htmlFor="token-name" className="text-sm font-medium text-fg">
                  {t("tokens.nameLabel")}
                </label>
                <Input
                  id="token-name"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder={t("tokens.namePlaceholder")}
                  maxLength={64}
                  autoFocus
                />
              </div>

              <div className="flex flex-col gap-1.5">
                <p className="text-sm font-medium text-fg">
                  {t("tokens.scopesLabel")}
                </p>
                <div className="flex flex-col gap-1">
                  {availableScopes.map((scope) => (
                    <label
                      key={scope.value}
                      className="flex cursor-pointer items-center justify-between gap-2 rounded-sm px-1 py-1 text-sm text-fg hover:bg-surface-subtle"
                    >
                      <span className="font-mono text-xs">{scope.value}</span>
                      <span className="flex items-center gap-2">
                        <span className="text-fg-secondary">
                          {t(scope.label)}
                        </span>
                        <Switch
                          checked={scopes.includes(scope.value)}
                          onCheckedChange={(checked) =>
                            toggleScope(scope.value, checked)
                          }
                        />
                      </span>
                    </label>
                  ))}
                </div>
              </div>

              <div className="flex items-center justify-between gap-2">
                <span className="text-sm font-medium text-fg">
                  {t("tokens.expiresLabel")}
                </span>
                <div className="flex items-center gap-2">
                  {neverExpires ? (
                    <span className="text-sm text-fg-secondary">
                      {t("tokens.expiresNever")}
                    </span>
                  ) : (
                    <span className="flex items-center gap-1.5">
                      <Input
                        type="number"
                        min={1}
                        max={3650}
                        value={days}
                        onChange={(e) => setDays(e.target.value)}
                        className="h-7 w-20"
                      />
                      <span className="text-xs text-fg-secondary">
                        {t("tokens.expiresDays", { n: days })}
                      </span>
                    </span>
                  )}
                  <Switch
                    checked={neverExpires}
                    onCheckedChange={setNeverExpires}
                  />
                </div>
              </div>
            </DialogBody>
            <DialogFooter>
              <Button variant="secondary" onClick={() => onOpenChange(false)}>
                {t("common.cancel")}
              </Button>
              <Button
                variant="primary"
                disabled={
                  create.isPending || !name.trim() || scopes.length === 0
                }
                onClick={() => create.mutate()}
              >
                {create.isPending && (
                  <Loader2 size={16} strokeWidth={1.65} className="animate-spin" />
                )}
                {t("tokens.createTitle")}
              </Button>
            </DialogFooter>
          </>
        ) : (
          <>
            <DialogHeader>
              <DialogTitle>{t("tokens.createdTitle")}</DialogTitle>
              <DialogDescription>{t("tokens.plainHint")}</DialogDescription>
            </DialogHeader>
            <DialogBody>
              <div className="flex items-stretch gap-1.5">
                <code
                  className={cn(
                    "min-w-0 flex-1 overflow-x-auto rounded-sm border border-accent/40 bg-accent-subtle px-2.5 py-2 font-mono text-sm text-fg",
                  )}
                >
                  {plainToken}
                </code>
                <Button
                  variant="primary"
                  onClick={() => {
                    navigator.clipboard
                      .writeText(plainToken)
                      .then(() => {
                        setCopied(true);
                        toastSuccess(t("common.copied"));
                      })
                      .catch(() => toastError(new Error(t("common.copyFailed"))));
                  }}
                >
                  {copied ? t("common.copied") : t("common.copy")}
                </Button>
              </div>
            </DialogBody>
            <DialogFooter>
              <Button variant="primary" onClick={() => onOpenChange(false)}>
                {t("common.close")}
              </Button>
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}

function TokensView() {
  const [searchParams] = useSearchParams();
  const tokensQuery = useQuery({
    queryKey: ["tokens"],
    queryFn: () => api.listTokens(),
  });

  const [createOpen, setCreateOpen] = useState(false);
  const [revokeTarget, setRevokeTarget] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  // ?create=1（命令面板入口）自动打开创建弹窗。
  const createParam = searchParams.get("create");
  const [consumedParam, setConsumedParam] = useState(false);
  if (createParam === "1" && !consumedParam) {
    setConsumedParam(true);
    setCreateOpen(true);
  }

  const tokens = tokensQuery.data ?? [];

  const revoke = async (id: string) => {
    setBusy(true);
    try {
      await api.revokeToken(id);
      invalidateTokens();
      toastSuccess(t("tokens.revoked"));
    } catch (err) {
      toastError(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h1 className="text-xl font-semibold text-fg">{t("tokens.title")}</h1>
          <p className="text-sm text-fg-secondary">{t("tokens.subtitle")}</p>
        </div>
        <Button variant="primary" onClick={() => setCreateOpen(true)}>
          <KeyRound size={16} strokeWidth={1.65} />
          {t("tokens.createTitle")}
        </Button>
      </div>

      <CreateTokenDialog open={createOpen} onOpenChange={setCreateOpen} />

      {tokensQuery.isPending ? (
        <TableSkeleton rows={4} cols={4} />
      ) : tokensQuery.isError ? (
        <ErrorState
          error={tokensQuery.error}
          onRetry={() => void tokensQuery.refetch()}
        />
      ) : tokens.length === 0 ? (
        <EmptyState
          icon={KeyRound}
          title={t("tokens.emptyTitle")}
          description={t("tokens.emptyDesc")}
          action={
            <Button variant="primary" onClick={() => setCreateOpen(true)}>
              {t("tokens.createTitle")}
            </Button>
          }
        />
      ) : (
        <div className="overflow-x-auto rounded-md border border-border bg-surface">
          <table className="w-full min-w-160 text-base">
            <thead>
              <tr className="border-b border-border text-left text-xs text-fg-secondary">
                <th className="px-3 py-2 font-medium">{t("tokens.nameLabel")}</th>
                <th className="px-3 py-2 font-medium">{t("tokens.prefixLabel")}</th>
                <th className="px-3 py-2 font-medium">{t("tokens.scopesLabel")}</th>
                <th className="px-3 py-2 font-medium">{t("tokens.lastUsedLabel")}</th>
                <th className="px-3 py-2 font-medium">{t("common.actions")}</th>
              </tr>
            </thead>
            <tbody>
              {tokens.map((token) => (
                <tr key={token.id} className="border-b border-border/60 last:border-b-0">
                  <td className="px-3 py-2.5">
                    <p className="text-sm font-medium text-fg">{token.name}</p>
                    <p className="font-mono text-xs text-fg-secondary">
                      {formatDateTime(token.created_at)}
                    </p>
                  </td>
                  <td className="px-3 py-2.5">
                    <code className="rounded-sm border border-border bg-surface-subtle px-1.5 py-0.5 font-mono text-xs text-fg">
                      {token.token_prefix}…
                    </code>
                  </td>
                  <td className="px-3 py-2.5">
                    <div className="flex flex-wrap gap-1">
                      {token.scopes.map((scope) => (
                        <span
                          key={scope}
                          className="rounded-[3px] border border-border px-1.5 py-0.5 font-mono text-xs text-fg-secondary"
                        >
                          {scope}
                        </span>
                      ))}
                    </div>
                  </td>
                  <td className="px-3 py-2.5 text-sm text-fg-secondary">
                    {token.revoked_at ? (
                      <span className="text-danger">{t("tokens.revoked")}</span>
                    ) : token.expires_at && new Date(token.expires_at) < new Date() ? (
                      <span className="text-warning">{t("tokens.expired")}</span>
                    ) : token.last_used_at ? (
                      formatRelativeTime(token.last_used_at)
                    ) : (
                      t("tokens.neverUsed")
                    )}
                  </td>
                  <td className="px-3 py-2.5">
                    {!token.revoked_at && (
                      <Button
                        variant="dangerSecondary"
                        size="sm"
                        onClick={() => setRevokeTarget(token.id)}
                      >
                        {t("tokens.revoke")}
                      </Button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <ConfirmDialog
        open={revokeTarget !== null}
        onOpenChange={(open) => {
          if (!open) setRevokeTarget(null);
        }}
        title={t("tokens.revokeConfirmTitle")}
        description={t("tokens.revokeConfirmDesc")}
        confirmText={t("tokens.revoke")}
        danger
        loading={busy}
        onConfirm={() => {
          if (revokeTarget) void revoke(revokeTarget);
          setRevokeTarget(null);
        }}
      />
    </div>
  );
}

export default function TokensPage() {
  return (
    <Suspense
      fallback={
        <div className="p-4 md:p-6">
          <TableSkeleton rows={4} cols={4} />
        </div>
      }
    >
      <TokensView />
    </Suspense>
  );
}
